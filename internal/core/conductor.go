package core

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Qreepex/show-mapper/internal/config"
	"github.com/Qreepex/show-mapper/internal/safe"
)

// ---------------------------------------------------------------------------
// Conductor: wires sources -> bindings -> targets.
// ---------------------------------------------------------------------------

// The Conductor owns all connector instances, matches source events against
// bindings and dispatches actions to targets. It is driven entirely by the
// config; Reload() performs a full restart of all instances (simple and
// correct for human-edited, low-churn configs).
type Conductor struct {
	sink Sink

	mu      sync.Mutex
	cfg     config.Config
	sources map[string]Source
	targets map[string]Target
	toggles map[string]bool            // binding key -> toggle state
	pages   map[string]string          // source id -> active page ("" without pages)
	held    map[string]map[string]bool // source id -> control id -> held down
	// thr holds the derived pressed-state of threshold bindings
	// (binding key -> currently over the threshold).
	thr        map[string]bool
	holdTimers map[string]*time.Timer      // binding key -> pending hold timer
	bindIndex  map[string][]config.Binding // "sourceID\x00controlID" -> bindings

	ctx    context.Context
	cancel context.CancelFunc
	// parentCtx is the ctx passed to Run; kept so Reload() can recreate
	// c.ctx with the same parent (otherwise instances survive shutdown).
	parentCtx context.Context
	wg        sync.WaitGroup

	// running is set once Run() has started the instance loops. A Reload
	// before that must only swap the config: spawning instances early would
	// orphan them (Run's rebuild replaces the instance maps), and orphaned
	// goroutines make every later shutdown wait forever.
	running bool

	// reloadMu serializes teardown + rebuild. Without it two concurrent
	// Reload() calls (a UI save racing the fs-watcher reload) could run
	// wg.Add concurrently with wg.Wait, which panics inside the runtime
	// ("WaitGroup misuse") and would kill the process mid-show.
	reloadMu sync.Mutex

	reconnectEvery time.Duration
}

// NewConductor builds a Conductor. Call Run() to start dispatching.
func NewConductor(cfg config.Config, sink Sink) *Conductor {
	if sink == nil {
		sink = NopSink{}
	}
	return &Conductor{
		sink:           sink,
		cfg:            cfg,
		sources:        map[string]Source{},
		targets:        map[string]Target{},
		toggles:        map[string]bool{},
		pages:          map[string]string{},
		held:           map[string]map[string]bool{},
		thr:            map[string]bool{},
		holdTimers:     map[string]*time.Timer{},
		bindIndex:      map[string][]config.Binding{},
		reconnectEvery: 5 * time.Second,
	}
}

// Config returns the current config.
func (c *Conductor) Config() config.Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// Run starts all instances and blocks until ctx is cancelled.
func (c *Conductor) Run(ctx context.Context) {
	c.reloadMu.Lock()
	c.mu.Lock()
	c.parentCtx = ctx
	c.ctx, c.cancel = context.WithCancel(ctx)
	c.running = true
	c.rebuildLocked()
	c.mu.Unlock()
	c.reloadMu.Unlock()

	<-ctx.Done()
	c.shutdownInstances()
	slog.Info("conductor stopped")
}

// Stop cancels the internal context (used after Reload-less shutdown).
func (c *Conductor) Stop() {
	c.mu.Lock()
	cancel := c.cancel
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Reload swaps the config and restarts all connector instances.
func (c *Conductor) Reload(cfg config.Config) error {
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	c.reloadMu.Lock()
	defer c.reloadMu.Unlock()

	// Tear down outside c.mu (connector Close/Connect can block), then swap.
	c.shutdownInstancesLocked()

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = cfg
	c.toggles = map[string]bool{}
	c.pages = map[string]string{}
	c.held = map[string]map[string]bool{}
	c.thr = map[string]bool{}
	c.rebuildLocked()
	return nil
}

func (c *Conductor) rebuildLocked() {
	c.sources = map[string]Source{}
	c.targets = map[string]Target{}
	c.bindIndex = map[string][]config.Binding{}
	c.pages = map[string]string{}
	c.held = map[string]map[string]bool{}
	if c.ctx == nil {
		// Run() hasn't been called yet (e.g. Reload on a fresh conductor).
		c.parentCtx = context.Background()
		c.ctx, c.cancel = context.WithCancel(c.parentCtx)
	}

	for _, sc := range c.cfg.Sources {
		src, err := NewSource(sc, SourceBuildContext{Profiles: c.cfg.Profiles})
		if err != nil {
			slog.Error("create source failed", "id", sc.ID, "type", sc.Type, "err", err)
			continue
		}
		c.sources[sc.ID] = src
	}
	for _, tc := range c.cfg.Targets {
		tgt, err := NewTarget(tc)
		if err != nil {
			slog.Error("create target failed", "id", tc.ID, "type", tc.Type, "err", err)
			continue
		}
		c.targets[tc.ID] = tgt
	}
	for _, b := range c.cfg.Bindings {
		k := indexKey(b.Source, b.Control)
		c.bindIndex[k] = append(c.bindIndex[k], b)
	}
	// Each source starts on its first declared page (or none at all).
	for _, sc := range c.cfg.Sources {
		if len(sc.Pages) > 0 {
			c.pages[sc.ID] = sc.Pages[0]
		}
	}

	if !c.running {
		// Run() has not started yet (config edited before serve, or a
		// programmatic Reload on a fresh conductor). Instances are created
		// lazily by Run's rebuild so no goroutine is ever orphaned.
		slog.Info("conductor configured (not started yet)",
			"sources", len(c.sources), "targets", len(c.targets), "bindings", len(c.cfg.Bindings))
		return
	}
	// ctx is captured here: instance goroutines must never read c.ctx (a
	// Reload replaces it, and an unsynchronized read is a data race that can
	// leave a goroutine waiting on the wrong context forever).
	ctx := c.ctx
	for id, src := range c.sources {
		c.wg.Add(1)
		go c.runSourceInstance(id, src, ctx)
	}
	for id, tgt := range c.targets {
		c.wg.Add(1)
		go c.runTargetInstance(id, tgt, ctx)
	}
	slog.Info("conductor (re)built",
		"sources", len(c.sources), "targets", len(c.targets), "bindings", len(c.cfg.Bindings))
}

// runSourceInstance connects (with retry/backoff) and pumps events until
// the conductor is shut down.
func (c *Conductor) runSourceInstance(id string, src Source, ctx context.Context) {
	defer c.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			slog.Error("source goroutine panicked (instance dropped)", "id", id, "panic", r)
			c.sink.Broadcast("connector.status", ConnectorStatus{
				ID: id, Kind: "source", Type: src.Type(),
				Status: Status{State: StateError, Detail: fmt.Sprintf("panic: %v", r)},
			})
		}
	}()
	log := slog.With("source", id)

	setStatus := func(st Status) {
		c.sink.Broadcast("connector.status", ConnectorStatus{
			ID: id, Kind: "source", Type: src.Type(), Status: st,
		})
	}

	setStatus(Status{State: StateConnecting})
	for {
		if err := src.Connect(ctx); err != nil {
			setStatus(Status{State: StateError, Detail: err.Error()})
			if IsPermanent(err) {
				log.Error("permanent connect failure (no retry)", "err", err)
				<-ctx.Done()
				return
			}
			log.Warn("connect failed, retrying", "err", err, "retryIn", c.reconnectEvery)
			select {
			case <-ctx.Done():
				return
			case <-time.After(c.reconnectEvery):
				continue
			}
		}
		break
	}
	log.Info("source connected")
	setStatus(src.Status())

	events := src.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			// One malformed event must never stop the source pump (or crash
			// the process): log it and keep the board live.
			_ = safe.Result(log, "source event dispatch", func() error {
				c.handleEvent(ev, src)
				return nil
			})
		}
	}
}

func (c *Conductor) runTargetInstance(id string, tgt Target, ctx context.Context) {
	defer c.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			slog.Error("target goroutine panicked (instance dropped)", "id", id, "panic", r)
			c.sink.Broadcast("connector.status", ConnectorStatus{
				ID: id, Kind: "target", Type: tgt.Type(),
				Status: Status{State: StateError, Detail: fmt.Sprintf("panic: %v", r)},
			})
		}
	}()
	log := slog.With("target", id)

	c.sink.Broadcast("connector.status", ConnectorStatus{
		ID: id, Kind: "target", Type: tgt.Type(), Status: Status{State: StateConnecting},
	})
	for {
		if err := tgt.Connect(ctx); err != nil {
			c.sink.Broadcast("connector.status", ConnectorStatus{
				ID: id, Kind: "target", Type: tgt.Type(),
				Status: Status{State: StateError, Detail: err.Error()},
			})
			if IsPermanent(err) {
				log.Error("permanent connect failure (no retry)", "err", err)
				<-ctx.Done()
				return
			}
			log.Warn("connect failed, retrying", "err", err, "retryIn", c.reconnectEvery)
			select {
			case <-ctx.Done():
				return
			case <-time.After(c.reconnectEvery):
				continue
			}
		}
		break
	}
	log.Info("target connected")
	c.sink.Broadcast("connector.status", ConnectorStatus{
		ID: id, Kind: "target", Type: tgt.Type(), Status: tgt.Status(),
	})

	<-ctx.Done()
}

// ConnectorStatus is broadcast to the UI whenever an instance changes state.
type ConnectorStatus struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // "source" | "target"
	Type   string `json:"type"`
	Status Status `json:"status"`
}

// InjectEvent pushes an externally produced event into a source (virtual
// surfaces like "sim"), where it flows through the normal dispatch path.
func (c *Conductor) InjectEvent(sourceID string, ev Event) error {
	c.mu.Lock()
	src, ok := c.sources[sourceID]
	c.mu.Unlock()
	if !ok {
		return fmt.Errorf("no source %q", sourceID)
	}
	inj, ok := src.(EventInjector)
	if !ok {
		return fmt.Errorf("source %q (%s) does not accept injected events", sourceID, src.Type())
	}
	return inj.Inject(ev)
}

// SnapshotConn is the per-instance part of Snapshot().
type SnapshotConn struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Type     string    `json:"type"`
	Status   Status    `json:"status"`
	Controls []Control `json:"controls,omitempty"` // sources only
	// Page is the active virtual page of a source (empty when it has none),
	// Pages the declared page list in order.
	Page  string   `json:"page,omitempty"`
	Pages []string `json:"pages,omitempty"`
}

// Snapshot returns the current runtime view for new WebSocket clients / REST.
func (c *Conductor) Snapshot() []SnapshotConn {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]SnapshotConn, 0, len(c.sources)+len(c.targets))
	for id, s := range c.sources {
		// Status()/Controls() touch connector state; a panic in one instance
		// must not make the whole UI snapshot endpoint fail.
		sc := safe.Value(slog.With("source", id), "snapshot", func() SnapshotConn {
			return SnapshotConn{ID: id, Kind: "source", Type: s.Type(), Status: s.Status(), Controls: s.Controls()}
		})
		sc.Page = c.pages[id]
		for _, cfgSrc := range c.cfg.Sources {
			if cfgSrc.ID == id {
				sc.Pages = cfgSrc.Pages
				break
			}
		}
		out = append(out, sc)
	}
	for id, t := range c.targets {
		out = append(out, safe.Value(slog.With("target", id), "snapshot", func() SnapshotConn {
			return SnapshotConn{ID: id, Kind: "target", Type: t.Type(), Status: t.Status()}
		}))
	}
	return out
}

// ---------------------------------------------------------------------------
// Event dispatch
// ---------------------------------------------------------------------------

func indexKey(sourceID, control string) string { return sourceID + "\x00" + control }

// handleEvent matches an event against bindings and dispatches actions.
// It never blocks a source's event goroutine for long: sends are quick
// (UDP); everything is broadcast to the UI for the live ticker.
func (c *Conductor) handleEvent(ev Event, src Source) {
	c.sink.Broadcast("source.event", ev)

	// Track held controls (for `requires` combinations) and threshold edges.
	c.trackControl(ev)

	c.mu.Lock()
	bindings := append([]config.Binding(nil), c.bindIndex[indexKey(ev.SourceID, ev.Control)]...)
	pageWinners := c.pageWinnersLocked(ev.SourceID)
	losesToCombination := c.combinationWinnersLocked(ev.SourceID)
	c.mu.Unlock()

	for _, b := range bindings {
		if !bindingSelectable(c, b, pageWinners, losesToCombination) {
			continue
		}
		switch {
		case b.Trigger == config.TriggerPressed && ev.Kind == EventPressed:
			c.dispatchPress(b, src)

		// release edge: pairs with `trigger: pressed` (momentary = press+release)
		// as well as standalone `trigger: released` bindings.
		case ev.Kind == EventReleased && b.Trigger == config.TriggerPressed:
			c.dispatchRelease(b)

		case ev.Kind == EventReleased && b.Trigger == config.TriggerReleased:
			c.dispatchReleaseOnly(b)

		case b.Trigger == config.TriggerHold && ev.Kind == EventPressed:
			c.armHold(b)

		case b.Trigger == config.TriggerHold && ev.Kind == EventReleased:
			c.disarmHold(b)

		case b.Trigger == config.TriggerValue && ev.Kind == EventValue:
			c.dispatchValue(b, ev.Value)

		case b.Trigger == config.TriggerThreshold && ev.Kind == EventValue:
			c.dispatchThreshold(b, src, ev.Value)
		}
	}
}

// conditionsMetLocked reports whether a binding's page + requires constraints
// hold right now.
func (c *Conductor) conditionsMetLocked(b config.Binding) bool {
	if b.Page != "" && c.pages[b.Source] != b.Page {
		return false
	}
	for _, req := range b.Requires {
		if !c.held[b.Source][req] {
			return false
		}
	}
	return true
}

// trackControl maintains the held-control set used by `requires`.
func (c *Conductor) trackControl(ev Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	set := c.held[ev.SourceID]
	if set == nil {
		set = map[string]bool{}
		c.held[ev.SourceID] = set
	}
	switch ev.Kind {
	case EventPressed:
		set[ev.Control] = true
	case EventReleased:
		delete(set, ev.Control)
	}
}

// pageWinnersLocked returns the KeyOf() of every binding that is specific to
// the source's ACTIVE page - these shadow global bindings for the same
// source/control/trigger.
func (c *Conductor) pageWinnersLocked(sourceID string) map[string]bool {
	out := map[string]bool{}
	for _, b := range c.cfg.Bindings {
		if b.Source == sourceID && b.Page != "" && b.Page == c.pages[sourceID] {
			out[b.KeyOf()] = true
		}
	}
	return out
}

// combinationWinnersLocked returns the KeyOf() of every binding whose
// `requires` are satisfied RIGHT NOW. A plain binding for the same
// control/trigger yields to those (and only to those) - so "A does X, but
// while L1 is held A does Y" works without dead-ending A when L1 is up.
func (c *Conductor) combinationWinnersLocked(sourceID string) map[string]bool {
	out := map[string]bool{}
	for _, b := range c.cfg.Bindings {
		if b.Source != sourceID || len(b.Requires) == 0 {
			continue
		}
		if b.Page != "" && c.pages[sourceID] != b.Page {
			continue
		}
		if c.conditionsMetLocked(b) {
			out[b.KeyOf()] = true
		}
	}
	return out
}

// bindingSelectable applies page + combination precedence and the requires
// check. Bindings that lose precedence do not run at all.
func bindingSelectable(c *Conductor, b config.Binding,
	pageWinners, combinationWinners map[string]bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b.Page != "" {
		if c.pages[b.Source] != b.Page {
			return false
		}
	} else if pageWinners[b.KeyOf()] {
		return false // a page-specific binding owns this control here
	}
	if len(b.Requires) == 0 && combinationWinners[b.KeyOf()] {
		return false // a requires-binding owns this control/trigger
	}
	for _, req := range b.Requires {
		if !c.held[b.Source][req] {
			return false
		}
	}
	return true
}

// dispatchThreshold implements trigger "threshold": analog value -> button
// edges with hysteresis, then the normal press/release payload flow.
func (c *Conductor) dispatchThreshold(b config.Binding, src Source, v float64) {
	key := b.Key()
	level := b.Threshold.LevelOrDefault()
	hyst := b.Threshold.HysteresisOrDefault()

	c.mu.Lock()
	was := c.thr[key]
	now := was
	if !was && v >= level {
		now = true
	} else if was && v <= level-hyst {
		now = false
	}
	if now == was {
		c.mu.Unlock()
		return
	}
	c.thr[key] = now
	set := c.held[b.Source]
	if set == nil {
		set = map[string]bool{}
		c.held[b.Source] = set
	}
	// A threshold-held control must satisfy `requires` of other bindings.
	if now {
		set[b.Control] = true
	} else {
		delete(set, b.Control)
	}
	c.mu.Unlock()

	if now {
		c.dispatchPress(b, src)
		return
	}
	// Release side of the gesture: same rules as a physical button release.
	if b.Mode == config.ModeToggle {
		return
	}
	if act, ok := releaseAction(b); ok && act.Address != "" {
		c.send(b, act)
	}
}

func (c *Conductor) dispatchPress(b config.Binding, src Source) {
	// `type: page` is handled here, not sent to a target: a page lives on the
	// source instance, so no network round-trip and no target required.
	if b.Action.Type == config.ActionPage {
		c.switchPage(b, src)
		return
	}
	var act Action
	var ok bool
	switch b.Mode {
	case config.ModeToggle:
		key := b.Key()
		c.mu.Lock()
		on := !c.toggles[key]
		c.toggles[key] = on
		c.mu.Unlock()
		act, ok = pressAction(b)
		if !on {
			act, ok = releaseAction(b)
		}
		c.updateFeedback(src, b, on)
	default: // momentary
		act, ok = pressAction(b)
	}
	if !ok || act.Address == "" {
		return
	}
	c.send(b, act)
}

func (c *Conductor) dispatchRelease(b config.Binding) {
	if b.Mode == config.ModeToggle {
		return // toggle: release edges don't re-send
	}
	// Only an explicitly configured release payload is sent here (Flash Off,
	// Temp Off, Key 0). A press-only action (Go+, Pause, ...) must not fire
	// again on release.
	act, ok := releaseAction(b)
	if !ok || act.Address == "" {
		return // nothing configured for release: normal for buttons
	}
	c.send(b, act)
}

// dispatchReleaseOnly handles `trigger: released` bindings: the release edge is
// their only edge, so the press payload is used when no release value is set.
func (c *Conductor) dispatchReleaseOnly(b config.Binding) {
	act, ok := releaseOnlyAction(b)
	if !ok || act.Address == "" {
		return
	}
	c.send(b, act)
}

func (c *Conductor) dispatchValue(b config.Binding, v float64) {
	act, ok := valueAction(b, v)
	if !ok {
		return
	}
	c.send(b, act)
}

// PageReport is broadcast as "source.page" whenever a source's active virtual
// page changes, so the UI can show the live page without extra polling.
type PageReport struct {
	Source string   `json:"source"`
	Page   string   `json:"page"`
	Pages  []string `json:"pages"`
}

// switchPage applies a `type: page` action: absolute (`action.page`) or
// relative with wrap-around (`action.pageDelta`).
func (c *Conductor) switchPage(b config.Binding, src Source) {
	c.mu.Lock()
	var pages []string
	for _, s := range c.cfg.Sources {
		if s.ID == b.Source {
			pages = s.Pages
			break
		}
	}
	c.mu.Unlock()
	if len(pages) == 0 {
		return // no pages declared (Warnings() flags the binding)
	}

	cur := c.ActivePage(b.Source)
	next := cur
	switch {
	case b.Action.Page != "":
		if containsStr(pages, b.Action.Page) {
			next = b.Action.Page
		}
	case b.Action.PageDelta != 0:
		i := 0
		for idx, p := range pages {
			if p == cur {
				i = idx
				break
			}
		}
		n := len(pages)
		i = ((i+b.Action.PageDelta)%n + n) % n // wrap in both directions
		next = pages[i]
	}
	if next == cur {
		return
	}
	if err := c.SetPage(b.Source, next); err != nil {
		slog.Debug("page switch failed", "source", b.Source, "page", next, "err", err)
		return
	}
	slog.Debug("page switched", "source", b.Source, "page", next, "binding", b.Key())
}

// ActivePage returns the page a source is currently on ("" when the source
// declares no pages). Used by the REST/WS snapshot.
func (c *Conductor) ActivePage(sourceID string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pages[sourceID]
}

// SetPage sets the live page of a source (manual switch from the UI). Only
// declared pages are accepted; an empty page resets to the first declared one.
func (c *Conductor) SetPage(sourceID, page string) error {
	c.mu.Lock()
	var pages []string
	found := false
	for _, s := range c.cfg.Sources {
		if s.ID == sourceID {
			pages = s.Pages
			found = true
			break
		}
	}
	if !found {
		c.mu.Unlock()
		return fmt.Errorf("no source %q", sourceID)
	}
	if len(pages) == 0 {
		c.mu.Unlock()
		return fmt.Errorf("source %q declares no pages", sourceID)
	}
	if page == "" {
		page = pages[0]
	} else if !containsStr(pages, page) {
		c.mu.Unlock()
		return fmt.Errorf("source %q has no page %q", sourceID, page)
	}
	current := c.pages[sourceID]
	c.pages[sourceID] = page
	c.mu.Unlock()
	if current != page {
		c.sink.Broadcast("source.page", PageReport{Source: sourceID, Page: page, Pages: pages})
	}
	return nil
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (c *Conductor) armHold(b config.Binding) {
	key := b.Key()
	d := time.Duration(b.HoldMs) * time.Millisecond
	if d <= 0 {
		d = 500 * time.Millisecond
	}
	c.mu.Lock()
	if t, exists := c.holdTimers[key]; exists {
		t.Stop()
	}
	c.holdTimers[key] = time.AfterFunc(d, func() {
		defer safe.Recover(slog.With("binding", key), "hold timer")
		c.mu.Lock()
		delete(c.holdTimers, key)
		ctx := c.ctx
		c.mu.Unlock()
		// After a shutdown/reload the timer may still fire once; sending then
		// would target a closed instance. Drop it instead.
		if ctx == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		default:
		}
		if act, ok := pressAction(b); ok && act.Address != "" {
			c.send(b, act)
		}
	})
	c.mu.Unlock()
}

func (c *Conductor) disarmHold(b config.Binding) {
	key := b.Key()
	c.mu.Lock()
	if t, exists := c.holdTimers[key]; exists {
		t.Stop()
		delete(c.holdTimers, key)
	}
	c.mu.Unlock()
	// Hold behaves like a long press; on release after a successful hold we
	// send the release action if one is configured (e.g. "stop" commands).
	act, ok := releaseAction(b)
	if ok && act.Address != "" {
		c.send(b, act)
	}
}

func (c *Conductor) updateFeedback(src Source, b config.Binding, on bool) {
	fb, ok := src.(FeedbackSink)
	if !ok {
		return
	}
	req := ControlFeedback{LED: &LEDState{Mode: "off"}}
	if on {
		req = ControlFeedback{LED: &LEDState{Mode: b.LEDMode(), Color: b.LEDColor()}}
	}
	// LED updates go through vendor code (RtMidi send); contain panics and
	// ignore failures - feedback is cosmetic, dispatch already happened.
	_ = safe.Result(slog.With("source", src.ID()), "control feedback", func() error {
		return fb.SetControlFeedback(b.Control, req)
	})
}

// ActionReport is broadcast as "target.action" after each dispatch.
type ActionReport struct {
	Binding string `json:"binding"`
	Ok      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	Action  Action `json:"action"`
}

func (c *Conductor) send(b config.Binding, act Action) {
	c.mu.Lock()
	tgt, ok := c.targets[b.Target]
	c.mu.Unlock()
	if !ok {
		// Dangling reference (target renamed/deleted): reported once by
		// config.Warnings(), so stay quiet here - this runs per event and
		// would otherwise flood the log at show time.
		slog.Debug("binding references missing target", "binding", b.Key(), "target", b.Target)
		return
	}

	report := ActionReport{Binding: b.Key(), Ok: true, Action: act}
	// A target implementation panicking on one action (bad arg type from a
	// hand-edited config, UDP socket torn down mid-reload) must not stop the
	// show: report it as a failed action and keep dispatching.
	err := safe.Result(slog.With("target", b.Target), "target send", func() error {
		return tgt.Send(act)
	})
	if err != nil {
		report.Ok = false
		report.Error = err.Error()
		slog.Warn("send failed", "target", tgt.ID(), "err", err)
	}
	c.sink.Broadcast("target.action", report)
}

// closeInstance runs one connector Close(), containing panics.
func (c *Conductor) closeInstance(kind, id string, close func() error) {
	defer safe.Recover(slog.With(kind, id), "connector close")
	if err := close(); err != nil {
		slog.Debug("connector close failed", "kind", kind, "id", id, "err", err)
	}
}

func (c *Conductor) shutdownInstances() {
	c.reloadMu.Lock()
	defer c.reloadMu.Unlock()
	c.shutdownInstancesLocked()
}

// shutdownInstancesLocked stops every instance. Caller must hold reloadMu
// (this is what makes Add/Wait safe against a concurrent Reload).
func (c *Conductor) shutdownInstancesLocked() {
	c.mu.Lock()
	cancel := c.cancel
	timers := c.holdTimers
	sources := c.sources
	targets := c.targets
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	for _, t := range timers {
		t.Stop()
	}
	// Instances exit on cancellation; wait before closing their devices so a
	// driver callback can never touch a closed port (use-after-free in RtMidi).
	c.wg.Wait()

	for id, src := range sources {
		c.closeInstance("source", id, src.Close)
	}
	for id, tgt := range targets {
		c.closeInstance("target", id, tgt.Close)
	}

	c.mu.Lock()
	c.holdTimers = map[string]*time.Timer{}
	// Fresh context for the next rebuild: instances created by a following
	// Reload must not inherit the context we just cancelled.
	parent := c.parentCtx
	if parent == nil {
		parent = context.Background()
	}
	c.ctx, c.cancel = context.WithCancel(parent)
	c.mu.Unlock()
}
