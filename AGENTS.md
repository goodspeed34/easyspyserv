# EasySpyServ development
Read local .vault-notes.md when present. Keep progress and handoff notes there.
Maintain README.md and ARCHITECTURE.md with code changes. Update protocol and
release evidence when behavior changes. Run gofmt, vet, tests and build.
Inspect staged changes for secrets. Keep environment files and captures private.
Preserve loopback defaults. Test network changes with a synthetic receiver.

## Receiver control
Keep the control service opt-in, authenticated and separate from sample traffic. Only loopback permits plaintext. Retune through serialized capture replacement with generation checks and rollback. Keep credentials out of process arguments, downstream environments and logs. Run the control race suite twenty times and verify shared synthetic acquisition before release.
