# tornstate

Your storage code passes every test. Then someone trips over the power cord.

tornstate is a small Go library for finding bugs that appear only after a crash. Your code
writes to a recording disk. tornstate rebuilds the states a power cut could leave behind and
runs your recovery check on each one.

```go
d := tornstate.NewDisk()
// ... write "old!", sync it, then replace it with a temp file and a rename ...

res, err := tornstate.Explore(d, 0, func(files tornstate.Files, acked []string) error {
	// Recover from files, then return an error if an invariant is broken.
	return nil
})
```

## what it finds

The tests save one small file five ways:

| method | result |
|---|---|
| overwrite in place | part new, part old: `"nld!"` |
| temp file + rename, no sync | the file is empty |
| same, plus directory sync | the file is still empty |
| same, plus file sync only | a save that was promised is gone |
| both syncs | every modelled state is fine |

They also catch a preallocated log that replays garbage because its records have no checksum.

## crashing the recovery too

Recovery can be interrupted as well. `ExploreRecovery` runs your recovery on every crash
state, crashes it at every point, then recovers again. In the tests, a log that says "add 10"
passes a single clean recovery, but adds twice when recovery itself crashes. A log that
says "set to 110" is safe.

## the model

- Each unsynced write is independently lost, cut off after any byte, or kept.
- With too many unsynced bytes for that, writes at that crash point are cut only halfway.
  `Result.HalfTearPoints` counts how often this happened.
- `Sync` makes a file's contents durable, not its name. `SyncDir` makes names durable.
- Unsynced creates, renames and removals survive in order, so a crash keeps some prefix of them.
- `Ack` records a promise. Your check sees every promise made before the crash.

## run the tests

You need the Go version in `go.mod` or newer.

```sh
go test -v ./...
```

## what is missing

- Passing means that no modelled state failed. It is not a proof about real hardware.
- A torn write keeps its first bytes. Later bytes arriving first, bit rot and drives that ignore flushes are not modelled.
- Names are persisted in order. Some filesystems may reorder them.
- States grow at least as fast as 3^n in unsynced writes. Past the limit, `Explore` returns
  `ErrTooManyStates` instead of claiming success.
- There is one flat directory, and no adapter for `os.File`.
- `ExploreRecovery` models one crash during recovery, not several in a row.

## prior work

The idea is well studied: see the ALICE and CrashMonkey research tools. For testing a whole
program through its system calls, look at
[wal-crash](https://github.com/ahmed-hashim-pro/wal-crash). tornstate is the small
version that lives inside `go test`.

MIT licensed.
