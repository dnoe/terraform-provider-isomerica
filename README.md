# Terraform Provider for Isomerica (`*hook.dev`)

Official Terraform provider (Protocol v6) for managing the 15-service [Isomerica](https://isomerica.net) `*hook.dev` webhook and B2B protocol API suite with a **single unified `iso_suite_*` API key** (or per-service API keys).

## Supported Resources
- `isomerica_sievehook_route` — SieveHook JSON filtering & deduplication routes
- `isomerica_maphook_route` — MapHook transformation & 1→N splitting routes
- `isomerica_spoolhook_queue` — SpoolHook encrypted store-and-forward queues
- `isomerica_joinhook_barrier` — JoinHook cross-protocol correlation barriers
- `isomerica_sftp_inbox` — Zero-disk SFTP push inboxes across 8 protocol services
- `isomerica_maphook_dictionary` — Shared MapHook crosswalk dictionaries
- `isomerica_spend_cap` — Monthly hard spend caps & alert webhooks across all 15 services
- `isomerica_smtp_route` — Inbound email-to-webhook routes (incl. CargoHook `stitch_timelines` & GPSHook `derived_events`)

## Data Sources
- `isomerica_suite_status` — Inspect unified `iso_suite_*` authentication and bundle status
- `isomerica_service_usage` — Inspect plan, current-period usage, and spend cap

## Example

See [`examples/complete-pipeline/main.tf`](examples/complete-pipeline/main.tf).

## Development

```bash
go vet ./...
go test -p 1 -race -count=1 ./...
go build .
```
