## What & why

<!--
One connector / one profile / one fix per PR. Link the issue if any.
Hardware profiles: state how you verified the mapping (see CONTRIBUTING.md).
-->

## Checklist

- [ ] Branched off an up-to-date `main` (no direct commits to `main`)
- [ ] Work split into reasonable, self-contained commits
- [ ] `make check` passes locally (vet, tests, svelte-check, builds)
- [ ] Docs updated (README status table / docs/* where applicable)
- [ ] New hardware data verified against the physical device (`midi monitor`)
- [ ] No new dependency without justification in this PR
- [ ] No `show-mapper.yaml`, built frontend assets, or secrets committed

## Release

- [ ] This PR is **not** a release request - tagging/releasing happens only
      when the maintainer explicitly asks for it (see
      [docs/releasing.md](../docs/releasing.md)).
