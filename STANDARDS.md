# capstone-bunrei standards

The judgement calls the standards-reviewer applies to capstone-bunrei, beyond what `mise run check`
enforces. Each is one line; the architecture pages hold the reasoning.

- `docproc/context/bunrei.md`: the boundary the service implements over docproc and docinfer; a change to it lands in docproc first.
- `architecture/standards/go-elemental/principles/topology-and-naming.md`: `cmd/server`, `internal/app`'s layer files, and the domain packages.
- `architecture/principles/composition-root.md`: `internal/app` builds each domain service from the infrastructure nodes it uses.
- `architecture/principles/service-client-module.md`: `client` holds everything that crosses the service's boundary and imports no package of the service.
- `architecture/principles/agent-separation.md`: the agent area in `.agent/`, the agent profile in `mise.agent.toml`, and `MISE_ENV=agent` in the Claude settings' `env`.
- `architecture/principles/comments.md`: every comment.
