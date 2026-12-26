# Garage M13 verification record

The release gate is the M13 exit test in the [Garage plan](./2026-12-25-garage.md) and the [classic-vehicle scenarios](./2026-12-26-garage-classics.md). Repeat the gate on one exact candidate based on the integrated M10, M11 and M14 commits and their prerequisites. M12 is deferred. M15 can be exercised separately. Use the [operator runbook](../../src/content/docs/en/advanced/garage-operations.mdx) for the independent restore.

## Upgrade and recovery matrix

| Path | SQLite | PostgreSQL | Acceptance evidence |
| --- | --- | --- | --- |
| Clean install | Pending candidate | Pending candidate | Garage starts disabled. Existing inventory, Value and Maintenance behavior matches the pre-opt-in expectations. Owner enables Garage for only the selected collection. |
| Design baseline `0e829c26d8da3a69a94ec6060738d9b7a89d453d` to candidate | Pending candidate | Pending candidate | Start the recorded baseline build, then preserve users, ordinary inventory, legacy maintenance and attachment bytes through the upgrade. |
| Pre-M0 main parent `a85df3d1212928efd460a32dcee5c3443c08a295` to candidate | Pending candidate | Pending candidate | This parent and the design baseline have identical tracked database migration directories. Compare their upgrade results using matching seed records. |
| M0 checkpoint `f88e61e952e3a8b893dc7c1ef38aa6cc7b1b3d8c` to candidate | Pending candidate | Pending candidate | Verify the database and blob checkpoint and restore the v2 collection archive independently. |
| First release checkpoint to candidate | Pending candidate | Pending candidate | Use the published first-release migration, and verify upgrades from the database and blob checkpoint and from the collection archive. |
| M5 logical backup into a separate database and blob store, then reopen | Exercised on M5 | Exercised on M5 | `TestGarageReleaseRecovery` creates the source through the pre-Garage migration checkpoint and the destination through migration `20261231000010`. This fixture uses the current application code and Goose migrations. The binary-to-binary rows above require running the actual baseline and intermediate builds. |
| Missing and recovered originals | Exercised on M5 | Exercised on M5 | A fresh backup fails when the original blob is missing. A previously captured archive restores the original bytes in isolation. |
| Latest full fixture, fresh calculation, remapped restore, and process restart | Pending candidate | Pending candidate | Compare corrected readings, catalog revisions, installed parts and tires, issue and coverage links, sale, costs, energy, and buyer history before and after restore. |
| Largest supported collection history and archive | Pending candidate | Pending candidate | Restore a generated archive at the declared supported history size on both databases. Record table counts, packed and unpacked sizes, runtime, temporary storage, and behavior at the limiting budget. Unit tests exercise individual row and table limits. |
| Paused workers, read access, archive, and rollback | Partial on M5 | Partial on M5 | Verify emergency stop blocks Garage writes while reads are available, then repeat the full rehearsal on the candidate with a quiesced database and paired blob snapshot. |

The M5 recovery fixture exercises three vehicle kinds, a generator with prior-owner evidence and DIY work, concurrent manufacturer, personal and track plans, correction history, separate blob storage, and reminder restore behavior. The two M4 browser regressions passed in Chromium, Firefox, and WebKit against a disposable SQLite instance. They cover real second-page meter selection in both editors and a pending schedule delete aborted on collection switch. The full fixture still needs the candidate’s seasonal tires, warranty claim, part transfer, reviewed imports, energy events and sale flow. In the integrated run, check the classic rollover and engine swap, winter storage, 30 + 12 hours of fork use, independent wheel/hub/tire history and the unknown-year bicycle restoration project. Use the same fixture to reconcile Maintenance, Value, Warranties, Insurance and Garage against source records.

The candidate should demonstrate 30 US mpg after the 4-gallon partial and 6-gallon fill over 300 miles, with both energy expenses counted once. For the sale, check $30,000 purchase plus $2,000 in net expenses minus $25,000 sale equals $7,000. Compare reports after restarting and restoring. Track totals and unknowns by currency. Verify that the default buyer history omits identifiers, contact details, private notes, locations, and unselected attachments. Check capture review before confirmation, including duplicates and out-of-order CSV, using only local stubs.

## Provisional rehearsal

The early rehearsal used provisional M14 `4a10150e1708c04e13f65bdc5622a40bbe519900` with the M13 changes applied locally. On SQLite and PostgreSQL 17, all six historical checkpoints upgraded through Goose `20261231000017`. All six historical collection ZIPs also imported into separate empty collections, remapped their item, maintenance, and attachment IDs, and retained the verified values and original attachment bytes after restarting the app.

`TestGarageReleaseMultiyear` checks the v15 round trip on both engines. The same disposable collection contains three catalog vehicle kinds, concurrent schedules, DIY generator work, a bicycle with an unknown model year, independent wheel, tire and tube histories, a transferred fork, and a classic car sold after a warranty reimbursement. It verifies a 45-mile rollover and 30 US mpg after correcting the linked counter, reviewed out-of-order CSV input, $2,000 net expenses and $7,000 realized ownership cost. The default buyer HTML matches byte for byte after reopening the source and after remapped restore and reopen. The sold vehicle is absent from the active Value and Coverage records and present in Former vehicles. `TestGarageReleaseRecovery` also covers original blob recovery and reminder resume without replay using a stub destination.

At 4 vehicles, 32 visits and 80 readings, the provisional summary and reminder projection used 4, 18 and 22 SQL statements respectively for Garage, Maintenance and reminder pages with either one or four vehicles. The daily worker averaged 150 statements across three runs with a stub destination. Appointments, renewals and coverage input rows are loaded once per reminder page. Warranty distance calculations still load meter history when a qualifying term needs it.

The browser checks passed on Chromium, Firefox and WebKit for catalog applicability reconfirmation, meter choices on later pages, and a schedule delete interrupted by a collection switch.

Repeat these checks on published ancestry with final M11 capture limits, refreshed M8 and M9, and the M4 pending expansion cap and launcher. Complete the classic engine swap and storage scenarios, the 30 + 12 hour fork usage and project reconstruction, the largest supported archive, the 100-vehicle performance run, and the independent operator rehearsal on that candidate.

## Historical build inputs

The [fixture runner](../../../.github/scripts/upgrade-test/garage-history.py) builds each pinned historical revision from a Git archive. It needs Go, Python 3.12 or newer, and Docker with `postgres:17-alpine` already available locally. All processes bind to loopback, and PostgreSQL uses freshly created disposable containers. Each source gets matching synthetic records through the historical REST API. The fixture records two users in separate collections, one inventory item, one completed maintenance entry, and one attachment. It verifies the original bytes and collection isolation and checks that the source-created logical ZIP contains the maintenance record and attachment.

```sh
history_root=$(mktemp -d)
mise exec -- python .github/scripts/upgrade-test/garage-history.py prepare "$history_root/fixtures"
```

Each checkpoint and engine gets its own directory with a SQLite backup or a PostgreSQL custom dump, a paired `blobs` directory, a `collection.zip` from the historical exporter, and a `manifest.json`. The manifest records the exact source commit, engine, migration, logical archive schema and checksum, and the fixture identities. The runner writes it after starting the historical binary against an independent copy and rechecking the records, attachment bytes, collection isolation and migration version.

The design and pre-M0 parent builds produced v1 archives on SQLite and PostgreSQL 17. The M0 build produced v2 archives on both engines. All six archives passed CRC and attachment checks, and all six database-and-blob checkpoints reopened with their originating builds. A direct upgrade from the pre-M0 parent to M0 also passed on both engines, reaching migration `20261231000004`. These historical rehearsals leave the integrated candidate's upgrade and import checks pending.

For a direct database upgrade, supply the integrated candidate binary and its expected Goose version. The verifier copies the checkpoint before starting the candidate. Add `--archive` to import `collection.zip` into an empty collection and restart before checking the result. The fixture runner confirms the disposable destination currency for v1 archives.

```sh
mise exec -- python .github/scripts/upgrade-test/garage-history.py verify \
  "$history_root/fixtures/pre-m0/postgres" "$candidate_binary" --migration "$candidate_migration"
```

## Reproduce the focused checks

Use a disposable PostgreSQL server listening on loopback with a role that can create and drop databases. Set `HOMEBOX_TEST_GARAGE_POSTGRES_DSN` to its connection string. The fixture creates unique databases and their own blob directories. Without the variable the PostgreSQL subtests explicitly skip.

```sh
cd backend
go test -count=1 -v ./internal/core/services \
  -run 'Test(GarageReleaseMultiyear|GarageReleaseRecovery|GarageExportChecksRestoreRowBudgets|GarageFirstReleaseCatalogReminderLoop)$'
HOMEBOX_GARAGE_PERF=smoke go test -count=1 -v ./internal/core/services \
  -run '^TestGarageReleasePerformance$'
```

For the full-scale baseline, choose a quiet host once the prerequisite branches have converged. Record CPU, RAM, available CPUs, Go and database versions, and storage type. Use `HOMEBOX_GARAGE_PERF=full` and a generous Go test timeout for fixture creation. The full fixture writes 100 vehicles, 10,000 service visits and 50,000 readings through the service layer. It builds an archive, streams it into a separate store, restores the records, and verifies all three counts. Capture process peak RSS with the platform’s `time` tool on the compiled test binary. The built-in measurement reports median and maximum elapsed time, driver statement attempts, total Go allocations per operation, and the change in live heap after GC.

## M5 smoke measurements

The small fixture used 4 vehicles, 32 visits, and 80 readings with M13 changes based on M5 head `9193366287e8b1a9e0cae8ee5b18fed59569bc7b`. The host was an Apple M5 Max with 64 GiB RAM, 18 Go CPUs, macOS arm64 and Go 1.27.5. PostgreSQL 17 ran in a local container. Driver instrumentation counts direct and prepared execution and query calls. The measurements include fixture request processing and driver overhead and exclude browser rendering.

| Operation | SQLite median | PostgreSQL median | Statements per operation on both |
| --- | ---: | ---: | ---: |
| Garage page with 1 vehicle | 226 µs | 2.05 ms | 3 |
| Garage page with 4 vehicles | 151 µs | 2.21 ms | 3 |
| Maintenance page with 1 vehicle | 1.30 ms | 23.00 ms | 18 |
| Maintenance page with 4 vehicles | 2.27 ms | 26.40 ms | 18 |
| Vehicle, schedules and service history detail | 2.74 ms | 33.90 ms | 41 |
| Two concurrent reading writes | 3.35 ms | 23.61 ms | 28 |
| Reminder projection with 1 vehicle | 1.52 ms | 15.08 ms | 19 |
| Reminder projection with 4 vehicles | 1.93 ms | 16.16 ms | 19 |
| Daily reminder pass using a stub destination | 12.27 ms | 91.64 ms | 135 |

At smoke size both list operations and the reminder projection used the same statement count for one and four vehicles. The four-vehicle Maintenance projection allocated about 0.9 MB per operation, and the daily pass allocated about 3.1 MB. The daily samples include initial delivery and subsequent evaluations. The median uses five samples per read/write case and three per daily worker case. The archive restored all fixture records on both engines, with an 18,927-byte SQLite archive and a 19,047-byte PostgreSQL archive. Exact compressed size can vary with fixture IDs. Set release latency, query, memory, worker, and archive budgets using repeated full-size runs on the integrated candidate. Keep that larger run opt-in and use the small fixture to catch functional regressions during routine development.
