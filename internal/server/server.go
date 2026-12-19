// Package server exposes the embedded web UI, the JSON REST API and the
// realtime WebSocket stream. All endpoint shapes are documented in
// docs/protocols.md.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Qreepex/show-mapper/internal/config"
	"github.com/Qreepex/show-mapper/internal/core"
	"github.com/Qreepex/show-mapper/internal/safe"
	"github.com/Qreepex/show-mapper/internal/updater"
	"github.com/Qreepex/show-mapper/internal/version"
)

// Server wires HTTP routes to the config store and the conductor.
type Server struct {
	cfgFile     *config.File
	cond        *core.Conductor
	hub         *Hub
	http        *http.Server
	openBrowser bool

	upmu    sync.Mutex
	upcache *updater.UpdateStatus
}

// New builds the server. hub receives broadcasts AND serves /ws.
func New(cfgFile *config.File, cond *core.Conductor, hub *Hub) *Server {
	s := &Server{cfgFile: cfgFile, cond: cond, hub: hub, openBrowser: cfgFile.Get().HTTP.ShouldOpenBrowser()}
	hub.SetSnapshot(s.snapshot)
	hub.SetClientHandler(s.handleClientMessage)

	cfg := cfgFile.Get()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/meta", s.handleMeta)
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("GET /api/config/warnings", s.handleConfigWarnings)
	mux.HandleFunc("PUT /api/config", s.handlePutConfig)
	mux.HandleFunc("GET /api/config/export", s.handleExportConfig)
	mux.HandleFunc("POST /api/config/import", s.handleImportConfig)
	mux.HandleFunc("GET /api/config/export/sections/{section}", s.handleExportSection)
	mux.HandleFunc("POST /api/config/import/section", s.handleImportSection)
	mux.HandleFunc("GET /api/system/interfaces", s.handleInterfaces)
	mux.HandleFunc("POST /api/presets/resolve", s.handleResolvePreset)
	mux.HandleFunc("POST /api/templates/expand", s.handleExpandTemplate)
	mux.HandleFunc("GET /api/update/status", s.handleUpdateStatus)
	mux.HandleFunc("POST /api/update/check", s.handleUpdateCheck)
	mux.HandleFunc("POST /api/update/apply", s.handleUpdateApply)
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/sources/{type}/inspect", s.handleInspect)
	mux.HandleFunc("GET /ws", hub.ServeWS)
	mux.HandleFunc("GET /", s.handleFrontend)

	s.http = &http.Server{
		Addr:              cfg.HTTP.Listen,
		Handler:           recoverPanics(logRequests(mux)),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s
}

// Run starts serving and blocks until ctx is done (graceful shutdown).
func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		ln, err := net.Listen("tcp", s.http.Addr)
		if err != nil {
			errCh <- fmt.Errorf("listen %s: %w", s.http.Addr, err)
			return
		}
		slog.Info("web UI listening", "addr", "http://"+s.http.Addr)
		if hint := wslLocalhostHint(s.http.Addr); hint != "" {
			slog.Info(hint)
		}
		if s.openBrowser {
			if err := OpenBrowser(openUIURL(s.http.Addr)); err != nil {
				slog.Debug("could not open browser", "err", err)
			}
		}
		errCh <- s.http.Serve(ln)
	}()
	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.http.Shutdown(shutCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// snapshot is the first WS message a client gets after connect.
func (s *Server) snapshot() Envelope {
	return Envelope{
		Type: "state.snapshot",
		TS:   time.Now(),
		Data: Snapshot{
			Version:    version.Version,
			Commit:     version.Commit,
			Connectors: s.cond.Snapshot(),
			Config:     s.cfgFile.Get(),
		},
	}
}

// ---------------------------------------------------------------------------
// inbound client.* messages (web UI → backend), see docs/protocols.md
// ---------------------------------------------------------------------------

func (s *Server) handleClientMessage(env Envelope) {
	switch env.Type {
	case "client.page":
		// Manual page switch from the UI. The conductor also switches pages
		// from `type: page` bindings; this path only changes the live state
		// (the configured start page stays the source's first declared page).
		var m struct {
			Source string `json:"source"`
			Page   string `json:"page"`
		}
		if err := remarshal(env.Data, &m); err != nil {
			slog.Debug("client.page: bad payload")
			return
		}
		if err := s.cond.SetPage(m.Source, m.Page); err != nil {
			slog.Debug("client.page: switch failed", "err", err)
		}
	case "client.sim":
		var m struct {
			Source  string  `json:"source"`
			Control string  `json:"control"`
			Kind    string  `json:"kind"`
			Value   float64 `json:"value"`
		}
		if err := remarshal(env.Data, &m); err != nil {
			slog.Debug("client.sim: bad payload")
			return
		}
		var kind core.EventKind
		switch m.Kind {
		case "pressed":
			kind = core.EventPressed
		case "released":
			kind = core.EventReleased
		case "value":
			kind = core.EventValue
		default:
			slog.Debug("client.sim: unknown kind", "kind", m.Kind)
			return
		}
		if err := s.cond.InjectEvent(m.Source, core.Event{
			Control: m.Control,
			Kind:    kind,
			Value:   m.Value,
			When:    time.Now(),
		}); err != nil {
			slog.Debug("client.sim: inject failed", "err", err)
		}
	}
}

// remarshal converts the loosely-typed Envelope.Data into a typed struct.
func remarshal(from any, into any) error {
	raw, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// ---------------------------------------------------------------------------
// REST handlers
// ---------------------------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "version": version.Version, "clients": s.hub.ClientCount(),
	})
}

func (s *Server) handleMeta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version":        version.Version,
		"commit":         version.Commit,
		"sourceTypes":    core.SourceTypeInfos(),
		"targetTypes":    core.TargetTypeInfos(),
		"triggers":       config.Triggers,
		"modes":          config.Modes,
		"actionTypes":    config.ActionTypes,
		"controlKinds":   config.ControlKinds,
		"ledStyles":      config.LEDStyles,
		"presets":        core.ActionPresetInfos(),
		"templates":      core.BindingTemplateWireInfos(),
		"customProfiles": filterCustomProfiles(s.cfgFile.Get().Profiles),
	})
}

// filterCustomProfiles groups user-defined profiles by connector type so the
// UI can merge them with the built-in ones from SourceTypeInfos.
func filterCustomProfiles(list []config.ProfileConfig) map[string][]config.ProfileConfig {
	out := map[string][]config.ProfileConfig{}
	for _, p := range list {
		out[p.Type] = append(out[p.Type], p)
	}
	return out
}

func (s *Server) handleGetConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfgFile.Get())
}

// handleConfigWarnings returns the non-fatal config problems (e.g. bindings
// pointing at a renamed/deleted source). The UI shows them as a hint; they
// never block a save.
func (s *Server) handleConfigWarnings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"warnings": nonNil(s.cfgFile.Get().Warnings())})
}

// nonNil keeps `warnings` a JSON array instead of null.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// applyNewConfig validates, persists, reloads and broadcasts a new config —
// shared by the JSON PUT and the YAML import endpoints.
func (s *Server) applyNewConfig(cfg config.Config) error {
	if err := config.Normalize(&cfg); err != nil {
		return err
	}
	prev := s.cfgFile.Get()
	// Reload first: it validates and restarts instances. If it fails, neither
	// the file nor the in-memory config has changed, so a bad save cannot
	// leave the running config and the file disagreeing at show time.
	reload := func(c config.Config) error {
		return safe.Result(slog.Default(), "conductor reload", func() error {
			return s.cond.Reload(c)
		})
	}
	if err := reload(cfg); err != nil {
		return err
	}
	s.cfgFile.Set(cfg)
	if err := s.cfgFile.Save(); err != nil {
		// Roll the runtime back so it keeps matching the file on disk: a
		// show must never run a config the operator cannot see in the file.
		if rbErr := reload(prev); rbErr != nil {
			slog.Error("config rollback after failed save also failed", "err", rbErr)
		}
		s.cfgFile.Set(prev)
		return fmt.Errorf("saving: %w", err)
	}
	// Broadcast the canonical form (defaults applied) so clients and disk agree.
	s.hub.Broadcast("config.updated", cfg)
	return nil
}

func (s *Server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var cfg config.Config
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid JSON: %w", err))
		return
	}
	if err := s.applyNewConfig(cfg); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "warnings": nonNil(s.cfgFile.Get().Warnings())})
}

// handleExportConfig lets users download the current config as YAML
// (port it to another machine by copying the file — same schema).
func (s *Server) handleExportConfig(w http.ResponseWriter, _ *http.Request) {
	cfg := s.cfgFile.Get()
	data, err := config.MarshalYAML(&cfg)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="show-mapper.yaml"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// handleImportConfig accepts a full YAML config upload (Content-Type can be
// anything; body is parsed as YAML) and applies it like a UI save.
func (s *Server) handleImportConfig(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("reading body: %w", err))
		return
	}
	cfg, err := config.Parse(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid YAML config: %w", err))
		return
	}
	if err := s.applyNewConfig(cfg); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "warnings": nonNil(s.cfgFile.Get().Warnings())})
}

// handleExportSection downloads a single section (bindings|sources|targets|profiles)
// as YAML — the "settings is individually savable" transport.
func (s *Server) handleExportSection(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("section")
	sf, err := config.SectionData(s.cfgFile.Get(), kind)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	data, err := config.MarshalSectionYAML(sf)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="show-mapper-%s.yaml"`, kind))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// handleImportSection merges an uploaded section file into the current config.
// mode: "upsert" (default; replace matching ids/keys, add new, keep others)
// or "replace" (drop existing entries of that section first).
func (s *Server) handleImportSection(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = config.MergeUpsert
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	sf, err := config.ParseSectionFile(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid section file: %w", err))
		return
	}
	cfg := s.cfgFile.Get()
	if err := cfg.MergeSection(sf, mode); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.applyNewConfig(cfg); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "merged": sf.Kind, "count": sf.Len(), "mode": mode})
}

// handleInterfaces lists local network interfaces (for per-instance NIC bind
// options, e.g. OSC localAddress; multiple instances may use different NICs
// simultaneously).
func (s *Server) handleInterfaces(w http.ResponseWriter, _ *http.Request) {
	ifaces, err := net.Interfaces()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := make([]NICInfo, 0, len(ifaces))
	for _, ifi := range ifaces {
		n := NICInfo{
			Name: ifi.Name, MAC: ifi.HardwareAddr.String(), MTU: ifi.MTU,
			Up:        ifi.Flags&net.FlagUp != 0,
			Multicast: ifi.Flags&net.FlagMulticast != 0,
			Loopback:  ifi.Flags&net.FlagLoopback != 0,
		}
		if addrs, err := ifi.Addrs(); err == nil {
			for _, a := range addrs {
				if ip, _, err := net.ParseCIDR(a.String()); err == nil && ip.To4() != nil {
					n.IPv4 = append(n.IPv4, a.String())
				}
			}
		}
		out = append(out, n)
	}
	writeJSON(w, http.StatusOK, map[string]any{"interfaces": out})
}

// presetResolveRequest is the body of POST /api/presets/resolve.
type presetResolveRequest struct {
	ID     string         `json:"id"`
	Params map[string]any `json:"params"`
}

// handleResolvePreset turns a preset + parameters into an ActionConfig the
// UI can store in a binding (helper modules like gma3 live behind this).
func (s *Server) handleResolvePreset(w http.ResponseWriter, r *http.Request) {
	var req presetResolveRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	action, err := core.ResolveActionPreset(req.ID, req.Params)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, action)
}

// ---------------------------------------------------------------------------
// preconfigured mappings (binding templates)
// ---------------------------------------------------------------------------

// templateExpandRequest is the body of POST /api/templates/expand. The
// server resolves the source's profile itself (so the UI never needs to
// reimplement profile auto-detection) and returns ready-to-save bindings.
type templateExpandRequest struct {
	Template string            `json:"template"`
	Source   string            `json:"source"`
	Target   string            `json:"target"`
	Params   map[string]string `json:"params"`
}

// handleExpandTemplate expands a binding template into concrete bindings for
// the current config's source/target pair.
func (s *Server) handleExpandTemplate(w http.ResponseWriter, r *http.Request) {
	var req templateExpandRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	cfg := s.cfgFile.Get()
	src, ok := findSource(cfg, req.Source)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Errorf("unknown source %q", req.Source))
		return
	}
	tgt, ok := findTarget(cfg, req.Target)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Errorf("unknown target %q", req.Target))
		return
	}

	profile, controls, err := s.controlsForSource(cfg, src)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	bindings, err := core.ExpandBindingTemplate(req.Template, core.TemplateExpandContext{
		Source:     src.ID,
		Target:     tgt.ID,
		TargetType: tgt.Type,
		Profile:    profile,
		Controls:   controls,
		Params:     req.Params,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": profile, "bindings": bindings})
}

// controlsForSource resolves the control inventory of a configured source the
// same way the connector does at runtime: built-in profile (explicit or
// auto-detected from the device name) first, then user-defined profiles.
func (s *Server) controlsForSource(cfg config.Config, src config.SourceConfig) (string, []core.Control, error) {
	typeInfo, ok := core.SourceType(src.Type)
	if !ok {
		return "", nil, fmt.Errorf("source %q: unknown type %q", src.ID, src.Type)
	}

	profile := src.Profile
	if profile == "" {
		device := config.OptionString(src.Options, "device", "")
		profile = matchProfileID(typeInfo.Profiles, device)
	}
	for _, p := range typeInfo.Profiles {
		if p.ID == profile {
			return p.ID, p.Controls, nil
		}
	}
	for _, p := range cfg.Profiles {
		if p.Type == src.Type && p.ID == profile {
			return p.ID, customProfileControls(p), nil
		}
	}

	// Last resort: what the live connector instance reports (covers sources
	// that need no profile/device at all, e.g. the virtual `sim` surface).
	if ctrls := s.connectorControls(src.ID); len(ctrls) > 0 {
		return profile, ctrls, nil
	}
	// Single-profile connectors: the choice is unambiguous.
	if len(typeInfo.Profiles) == 1 {
		return typeInfo.Profiles[0].ID, typeInfo.Profiles[0].Controls, nil
	}
	if profile == "" {
		return "", nil, fmt.Errorf("source %q: no board profile set and none matched the device name - pick one in Sources", src.ID)
	}
	return profile, nil, fmt.Errorf("source %q: profile %q not found", src.ID, profile)
}

// matchProfileID mirrors the connector-side device-name auto-detection
// (case-insensitive substring, first match wins).
func matchProfileID(profiles []core.ProfileSummary, device string) string {
	lower := strings.ToLower(device)
	if lower != "" {
		for _, p := range profiles {
			for _, m := range p.Match {
				if strings.Contains(lower, strings.ToLower(m)) {
					return p.ID
				}
			}
		}
	}
	return ""
}

// customProfileControls adapts a user-defined profile to the core.Control
// inventory the UI (and template expansion) work with.
func customProfileControls(p config.ProfileConfig) []core.Control {
	out := make([]core.Control, 0, len(p.Controls))
	for _, c := range p.Controls {
		ctl := core.Control{ID: c.ID, Label: c.Label, Kind: core.ControlKind(c.Kind), HasLED: c.HasLED}
		if ctl.Label == "" {
			ctl.Label = c.ID
		}
		if c.Row != nil {
			ctl.Row = *c.Row
		}
		if c.Col != nil {
			ctl.Col = *c.Col
		}
		out = append(out, ctl)
	}
	return out
}

func (s *Server) connectorControls(id string) []core.Control {
	for _, c := range s.cond.Snapshot() {
		if c.Kind == "source" && c.ID == id {
			return c.Controls
		}
	}
	return nil
}

func findSource(cfg config.Config, id string) (config.SourceConfig, bool) {
	for _, s := range cfg.Sources {
		if s.ID == id {
			return s, true
		}
	}
	return config.SourceConfig{}, false
}

func findTarget(cfg config.Config, id string) (config.TargetConfig, bool) {
	for _, t := range cfg.Targets {
		if t.ID == id {
			return t, true
		}
	}
	return config.TargetConfig{}, false
}

// ---------------------------------------------------------------------------
// self-update (optional; enabled when updates.repo is configured)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// self-update (optional; enabled when updates.repo is configured)
// ---------------------------------------------------------------------------

func (s *Server) updatesRepo() string {
	if u := s.cfgFile.Get().Updates; u != nil {
		return strings.TrimSpace(u.Repo)
	}
	return ""
}

// CheckForUpdate runs a check, caches and broadcasts its result. Used by the
// manual endpoint and the startup auto-check (updates.autoCheck).
func (s *Server) CheckForUpdate() updater.UpdateStatus {
	st := updater.Check(s.updatesRepo())
	s.upmu.Lock()
	s.upcache = &st
	s.upmu.Unlock()
	if st.Available {
		s.hub.Broadcast("update.available", st)
	}
	return st
}

func (s *Server) handleUpdateStatus(w http.ResponseWriter, _ *http.Request) {
	s.upmu.Lock()
	cached := s.upcache
	s.upmu.Unlock()
	if cached != nil && cached.Repo == s.updatesRepo() {
		writeJSON(w, http.StatusOK, cached)
		return
	}
	st := updater.BaseStatus(s.updatesRepo())
	writeJSON(w, http.StatusOK, &st)
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, _ *http.Request) {
	if s.updatesRepo() == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("updates.repo not configured — set it to your GitHub \"owner/repo\" first"))
		return
	}
	st := s.CheckForUpdate()
	writeJSON(w, http.StatusOK, &st)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, _ *http.Request) {
	s.upmu.Lock()
	cached := s.upcache
	s.upmu.Unlock()
	if cached == nil || cached.LatestVersion == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("no update detected yet — run check first"))
		return
	}
	if err := updater.Apply(*cached); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("update failed: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": fmt.Sprintf("updated to %s — restart show-mapper to run the new version (on Windows a show-mapper.old.exe may remain; safe to delete)", cached.LatestVersion),
	})
}

func (s *Server) handleState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"connectors": s.cond.Snapshot(),
		"configPath": s.cfgFile.Path,
	})
}

// ---------------------------------------------------------------------------
// frontend (embedded SPA with history-fallback)
// ---------------------------------------------------------------------------

// handleInspect runs the inspector of a source type (e.g. list MIDI ports).
func (s *Server) handleInspect(w http.ResponseWriter, r *http.Request) {
	typ := r.PathValue("type")
	if !containsStr(core.SourceTypes(), typ) {
		writeError(w, http.StatusNotFound, fmt.Errorf("unknown source type %q", typ))
		return
	}
	res, err := core.InspectSourceType(typ)
	if err != nil {
		// e.g. MIDI in a CGO_ENABLED=0 build — a 200 with ok:false keeps the
		// UI able to render a helpful message instead of a hard error.
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if res == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("source type %q has no inspector", typ))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

// ---------------------------------------------------------------------------
// Frontend (embedded SPA with history-fallback)
// ---------------------------------------------------------------------------

func (s *Server) handleFrontend(w http.ResponseWriter, r *http.Request) {
	fsys, err := frontendFS()
	if err != nil {
		http.Error(w, "frontend not embedded", http.StatusInternalServerError)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	info, err := fs.Stat(fsys, path)
	if err != nil || info.IsDir() {
		// SPA fallback (SvelteKit adapter-static emits 200.html for this).
		// 404 for missing asset-ish paths instead of serving HTML for typos.
		if strings.Contains(path, ".") && !strings.HasSuffix(path, ".html") {
			http.NotFound(w, r)
			return
		}
		path = "200.html"
	}
	http.ServeFileFS(w, r, fsys, path)
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	// errors.Join output is newline-separated; surface as list for the UI.
	parts := strings.Split(err.Error(), "\n")
	writeJSON(w, status, map[string]any{"ok": false, "errors": parts})
}

// ---------------------------------------------------------------------------
// WSL convenience: WSL2's localhost relay dies occasionally (hibernation,
// VPNs, Hyper-V wedging). Detect it and print how to reach the UI anyway.
// ---------------------------------------------------------------------------

func isWSL() bool {
	data, err := os.ReadFile("/proc/version")
	return err == nil && strings.Contains(strings.ToLower(string(data)), "microsoft")
}

// wslLocalhostHint returns a non-empty log hint when running in WSL bound to loopback.
func wslLocalhostHint(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || !isWSL() {
		return ""
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return ""
	}
	return "WSL detected: if http://localhost:" + port + " is unreachable from Windows, " +
		"run `wsl --shutdown` in Windows first (broken relay), or restart with " +
		"-listen 0.0.0.0:" + port + " and open http://<wsl-ip>:" + port +
		" (find it via `ip -4 addr show eth0`)"
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// recoverPanics turns a handler panic into a 500 instead of a dropped
// connection. net/http already recovers per connection, but it kills the
// socket without telling the UI what happened, and it logs the raw stack to
// the process log. show-mapper runs unattended during shows: a broken
// handler must degrade to one failed request.
func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rw := &statusRecorder{ResponseWriter: w}
		defer func() {
			if rec := recover(); rec != nil {
				safe.Report(slog.Default(), r.Method+" "+r.URL.Path, rec)
				if !rw.wrote {
					// Nothing sent yet: answer with a proper JSON error the UI
					// can display instead of a truncated response.
					writeError(rw, http.StatusInternalServerError, fmt.Errorf("internal error: %v", rec))
				}
			}
		}()
		next.ServeHTTP(rw, r)
	})
}

// statusRecorder remembers whether the handler already started the response,
// so the panic handler does not write a second status line.
type statusRecorder struct {
	http.ResponseWriter
	wrote bool
}

func (s *statusRecorder) WriteHeader(status int) {
	s.wrote = true
	s.ResponseWriter.WriteHeader(status)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	s.wrote = true
	return s.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer (needed by
// the WebSocket handler, which hijacks the connection).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api") {
			slog.Debug("http", "method", r.Method, "path", r.URL.Path)
		}
		next.ServeHTTP(w, r)
	})
}
