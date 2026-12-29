# Waiting room replication and recovery

The waiting room meters traffic. Ticket inventory and redemption remain authoritative in PostgreSQL.

## Configure each API instance before opening sales

Set `WAITING_ROOM_REQUIRED_REPLICAS` consistently across the fleet. Unset or 0 preserves standalone operation and provides no replica confirmation. Positive values require Redis at startup. Use the number of eligible replicas that must acknowledge every result. For a primary with one eligible replica use 1. If the service cannot provide the required acknowledgements, admissions and queue responses will be unavailable. Do not enable this mode on the single-node Compose deployment.

Confirm support for Lua scripts, Redis WAIT and connection affinity through the actual provider endpoint. A proxy that multiplexes commands across connections is unsuitable. Test the endpoint and client pool under expected peak polling load. Do not mix protected and unprotected instances during an active sale.

## Interpret results

A join or admission update may execute even if its confirmation times out. The service waits up to 300 ms in Redis for the configured replica count on the same connection as the script. Network and pool delays are additional. A poll writes a five-second marker so the connection covers earlier writes without extending queue lifetime. The API returns HTTP 503 with Retry-After 1 on store failure. Retry the same event and authenticated buyer. Never create a replacement identity, clear the queue or mark an uncertain attempt admitted.

## Failover gate

WAIT confirms replication in memory. It cannot guarantee persistence, select a promotion target, prevent a split brain or prove that a replacement has the full history. A healthy-replica count alone also cannot prove that an individual join replicated.

1. Suspend admission and checkout while the provider fences the old primary. Account for previously issued tokens.
2. Confirm that the promotion target contains the acknowledged history. If this cannot be established, keep sales paused and escalate for reconciliation.
3. Re-establish the required replicas and verify queue order, admission cutoff, token behavior and idempotent retry. Avoid lowering the required count to restore service.
4. Rehearse automatic reconnection and failover under load on the deployment topology before release.

The standalone Redis regression uses `UDUXPASS_TEST_REDIS_SOCKET` with a disposable standalone socket and `go test -race ./internal/usecases/waitingroom -run TestRedisQueueLive -count=1` from backend. The tests mutate synthetic keys. Never point them at a shared instance.
