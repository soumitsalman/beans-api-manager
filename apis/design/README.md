# Internal design records

**Last verified:** 2026-12-16  
**Owner role:** documentation steward

These documents contain internal proposals, research snapshots, and design decisions. The public API contracts live in `config/beans.oas.json` and `config/espresso.oas.json`; running behavior is defined by the service implementation.

Each record identifies its status, authority, audience, review date, owner, and replacement when applicable:

- `current`: an active decision within its stated scope.
- `target`: a proposal or intended direction, without an implementation guarantee.
- `historical`: a dated record whose claims must be checked before reuse.
- `superseded`: replaced by the document identified in its metadata.
- `generated`: produced from another authoritative source.

Research under `.research/` retains its original evidence dates. Lifecycle metadata does not establish current vendor behavior or validate customer demand.

Follow the [documentation contribution guide](../../docs/CONTRIBUTING.md) when updating public contracts and portal pages.
