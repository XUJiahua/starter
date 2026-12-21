# Starter bounded transport profile

This is an additional local patch on the exact source documented in PATCHES.md.
The original writer deadline synchronization patch and its regression workloads
remain. LICENSE, README, go.mod, go.sum and PATCHES.md are unchanged. The original
23-file hashes remain in contracts/advanced/remotedialer-provenance.json; the
separate remotedialer-starter-patches.json lists every before/after/new-file hash.
Modified files are not described as identical to that source.

Profile starter-tunnel/2 requires X-Starter-Tunnel-Protocol: 2 on both sides of
upgrade. The Starter edge helper rejects an absent/different response; server
rejects old/future/duplicate request versions. This is deliberately not a generic
Rancher/HA drop-in: peer AddClient/RemoveClient, legacy Pause/Resume and unknown
controls reject. Data/Connect/Error/Sync keep varint framing; WindowAck adds an
8-byte cumulative consumed-byte counter. Both distributed binaries must use the
same profile. No new dependency or toolchain metadata is introduced here.

Limits are fixed:8 streams/session,128KiB receive ring,16KiB DATA, bounded control
payloads/sync8 IDs,32 writer jobs,5s frame/write watchdog. Independent send credit
prevents in-flight bursts from overflowing a slow stream's fixed ring. Only
actual reads grant credit; acknowledgements coalesce and reject overgrant or
regression. A shared reader never waits for application drain or network writes.
Queues are bounded; saturation/invalid frames close the stream/session explicitly.

One writer owns Gorilla deadline changes under the original writer mutex. It
does not spawn a writer per call. Queued cancellation clears payload references;
expired queued work cannot send later. Claimed jobs canceled before handing a
frame to Gorilla skip without aborting sibling streams. Once a frame enters the
shared socket write, its actual socket outcome is final: a completed physical
write returns success even if a stream context is later canceled, and a real
socket write error is preserved rather than replaced by stream cancellation.
Callers wait for that actual frame outcome within the original minimum
parent/explicit/5s socket deadline and session-close bound; queued/claimed
cancellation still returns cancellation without writing. A failed/partial frame
aborts the WS; control queue overflow/undelivered hard-deadline controls are
explicit session failures. Cancellation never pretends an interrupted frame can
be reused, and no frame is retried automatically.
Pong replies coalesce per RFC6455. A generation-checked frame timer terminates
incomplete frames without imposing a5s idle connection timeout. Read deadlines
are protected and wake waiters. Local cancellation discards buffered data;
graceful EOF drains prior data. Close joins the writer, frame watchdogs, root abort callback and every admitted
target worker, including streams already removed from the map. Admission prevents
WaitGroup adds after close; clientDial never calls Session.Close or joins itself.
A stopped target's two blocked copies are interrupted by closing only that dial's
socket with a bounded, joined context.AfterFunc callback.

Owned TCP sockets request32KiB receive/8KiB send buffers (Linux actual64KiB/16KiB). Linux effective values are
measured separately, not inferred from setter parameters. No sysctl is changed.
The1MiB aggregate/stream,8/edge,16/global and RSS/latency limits remain as frozen
in plans/009-BOUNDED-TRANSPORT.md. Full integrated two-edge capacity/revocation
is a separate mandatory gate; these limits do not claim production throughput.

Regression commands (results are recorded against a fixed Source in009-LEDGER):

```
go test -race -count=1 ./...
go vet ./...
```

The nested module is tested explicitly. Original1000 heartbeat/data and32MiB
blocked writer tests retain their actual workloads/assertions, adding only new
writer cleanup. The low-level socket wrapper retains that raw write workload;
logical RPC DATA/frame encoders enforce the new payload limit. Separate tests
exercise a legal frame on a genuinely blocked TCP socket, deadline/cancellation,
no late queued write, malformed/huge real WSS frames, partial frame timeout,
slow consumers/another stream, exact32MiB streaming upload across many ACKs,
8-stream admission, socket/pipe/callback close and Linux kernel buffer accounting.

The concurrent CONNECT submission experiment in starter_bounds_test.go uses two
actual Session.Dial callers, a pre-enqueue barrier and an actual WSS receiver.
It records only bounded numeric IDs, checks useful target traffic and an existing
sibling, then joins owned workers. This test addition alone does not fix or prove
the historical broad protocol rejection; execution and any sender repair are
tracked separately in 009-BOUNDED-TRANSPORT.md and 009-LEDGER.md. Protocol1 and all
receiver validation/resource deadlines remain unchanged by this experiment.

The sender now holds one cancellation-aware session gate across connection-ID
allocation/admission and CONNECT submission, preserving the receiver's existing
strict monotonic/duplicate/replay rejection under legal concurrent Dial callers.
No wire/version, receive-loop, queue/buffer/stream limit or write deadline change.
The gate adds no worker; root/caller cancellation wakes waiting callers before
allocation, and Close never waits for this gate. Real WSS ordering/sibling/target
regression, canceled-waiter no-allocation checks and malicious duplicate/replay
negatives complement the existing lifecycle/race/upload/budget regressions.

Ordinary-log privacy counterexamples use a real accepted TLS/WSS close frame and
an isolated legacy-environment child. The first captures the logger in test
memory and emits only a boolean; the second separately reports flag activation,
not an unobserved payload dump. No buffer, peer text, canary or real credentials
are emitted. These are test-only until their red/green and any minimal server
log/environment overlay repair are recorded in the task ledger.

Finite privacy regressions retain the negative close-text observation. An isolated child explicitly selects Debug level and the legacy environment; real WSS DATA round trip and separately injected bounded error-control text are checked only as booleans after a later successful processing fence. No raw capture/marker/secret is output. Log capture is mutex-protected; no Starter/platform logger configuration is changed.

Legacy environment privacy patch: remove only Session init's automatic CATTLE_TUNNEL_DATA_DEBUG activation. Actual real WSS incoming bounded Error text became visible at explicitly selected Debug level with that flag, while DATA and normal close text were not visible. Exported PrintTunnelData remains false by default for source compatibility; Starter has no enabling setting. Server raw Info error entries are not changed under an unproved leakage claim. No wire, budgets, HA or worker change. Historical negative and red observations are retained in009-LEDGER; synthetic child reports booleans only.

## Private finite failure snapshots

At existing connect-submit and stream read/write failure returns, preserve a
finite operation/context/connection-error snapshot before local cleanup. The
wrapper preserves original Error/Unwrap and errors.Is/As; a deeper existing
snapshot is not replaced. Raw sentinels (including EOF and context cancellation)
remain identical, so those paths may have unknown diagnostic metadata. No wire
field, cancellation, deadline, queue, buffer or worker behavior changes.
Memory-only tests cover immutable snapshots, finite values and error contracts;
they do not reproduce a network failure or identify a cancellation initiator.

Direct net.Error assertions also retain their original Timeout/Temporary
semantics; plain errors do not acquire that interface. A memory-only positive
and wrapped-negative test guards this distinction.


## Controller-owned admission handshake metadata

`ServeHTTPWithHeaders` accepts explicitly constructed controller response metadata
for the actual authenticated 101. `ServeHTTP` delegates with nil and retains its
existing behavior. Protocol validation and authentication still precede Upgrade;
the fixed protocol response cannot be overridden. Starter constructs only bounded
build/config/capability acknowledgment fields from private connection context,
never by forwarding Agent headers. This is compatibility negotiation, not an
admission proof. No framing, flow-control, negative probe, queue, worker, stream,
timeout or RSS allowance changes. A real TLS handshake regression covers trusted
ACK origin and unauthenticated refusal; Module tests own nonce/proof binding.
The previously unexplained local nested race remains a separate unresolved risk.

## Causal one-way Sync (protocol 2)

Only the Agent/client ping loop serially publishes Sync, through the existing
FIFO writer. The nonnegative connID header is the highest successfully admitted
CONNECT ID at the same locked instant as the sorted active-ID payload (still
at most eight IDs/64 bytes). This watermark survives removing all connections;
it is not the allocator sentinel or the maximum remaining active ID.
The controller rejects negative/future/regressing watermarks, malformed IDs and
IDs above the watermark before any mutation. Equal watermarks may describe
subsequent closures. It reconciles only absent IDs at or below the watermark
under the same lock: a delayed snapshot cannot cancel a newer HTTP stream.
The Agent rejects reverse Sync. Windows, queue/frame bounds, deadlines and
EOF/Close contracts are unchanged. Both binaries and their approved metadata
require protocol 2 with no old-peer fallback. The independent credential hash
domain remains starter-tunnel/1; existing registration secrets are unchanged.
