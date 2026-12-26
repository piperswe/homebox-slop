# Garage M13 verification record

The release gate is the M13 exit test in the [Garage plan](./2026-12-25-garage.md) and the [classic-vehicle scenarios](./2026-12-26-garage-classics.md). Repeat the gate on one exact candidate based on the integrated M10, M11 and M14 commits and their prerequisites. M12 is deferred. M15 can be exercised separately. Use the [operator runbook](../../src/content/docs/en/advanced/garage-operations.mdx) for the independent restore.

## Upgrade and recovery matrix

The first published integration rehearsal used M14 `079fccd3d7259859bcef21542bada9269be28fe5` with M13 through `160b123f80ffa6fedf1bad59f40c5b774ea3e7cb`. The binary started at migration `20261231000017` on SQLite and PostgreSQL 17. The matrix below describes that run. Repeat it against the settled release candidate.

| Source checkpoint | Application source | Original collection archive | SQLite database and blobs / ZIP | PostgreSQL database and blobs / ZIP |
| --- | --- | --- | --- | --- |
| Design baseline | `0e829c26d8da3a69a94ec6060738d9b7a89d453d` | v1 | Pass / Pass | Pass / Pass |
| Pre-M0 main parent | `a85df3d1212928efd460a32dcee5c3443c08a295` | v1 | Pass / Pass | Pass / Pass |
| M0 | `f88e61e952e3a8b893dc7c1ef38aa6cc7b1b3d8c` | v2 | Pass / Pass | Pass / Pass |
| Published first release | `3e683869d0649936940f0b22a1fd5c091715fbb8` | v8 | Pass / Pass | Pass / Pass |

The 16 cases use outputs of the actual historical applications. The verifier opens copies of the database and blob checkpoints in the candidate, and separately imports the original collection ZIP into an empty collection. It restarts the candidate, checks user and collection isolation, compares the legacy maintenance record with the source, and reads the original attachment bytes. The ZIP path remaps the item, maintenance and attachment IDs. The pre-M0 parent also upgraded directly to M0 on both databases.

The candidate test suite additionally covers clean installs, opting in one disposable collection, the emergency stop and the M4 browser regressions. The regressions check later-page meter selection on Schedule and Catalog and an interrupted deletion when the active collection changes.

## Whole fixture and operator handoff

`TestGarageReleaseMultiyear` compares the live fixture, a reopened source and a v15 archive restored to a separate database and blob store. The fixture contains three catalog vehicle kinds, concurrent plans, DIY generator work, seasonal tires, a confirmed rollover and engine swap, a winter motorcycle with three distinct operations on one invoice, and a mixed bicycle build with an unknown year and a stored original hub. Fitment history distinguishes the wheel, tire, tube and hub. A conflicting axle standard requires owner review. The restoration task keeps its original attachment, part and shelf references.

The classic car's 4- and 6-gallon fills are separate expenses, and a corrected linked reading yields 30 US mpg over 300 miles. A $30,000 purchase, $2,000 net expenses and a $25,000 sale produce $7,000 realized cost. The fixture includes a warranty reimbursement and reviewed out-of-order CSV. It compares the default buyer HTML byte for byte, checks private strings are absent, verifies the sold item remains available in Former vehicles and item-level warranty history, and checks active Value, Warranties and Insurance entries against source values.

The fork has 42 confirmed mounted hours across two hosts, with unknown use before the first observed fit. A separate, explicitly updated component counter supports a 50-hour rule with 8 hours remaining. Automatic synchronization of the counter from installation periods and automatic reset of that component schedule from a host visit are outside the current workflow. Only the new host receives the $95 visit. The part's work record keeps the remapped active installation reference.

Use a disposable PostgreSQL 17 server on loopback and set `HOMEBOX_TEST_GARAGE_POSTGRES_DSN` as described below. Give the second operator both archives and their corresponding expected HTML files through the same protected channel. The test writes them to a newly created directory.

```sh
bundle=$(mktemp -d)
HOMEBOX_GARAGE_RELEASE_FIXTURE_OUT="$bundle" mise exec -- go -C backend test -count=1 -v ./internal/core/services \
  -run '^TestGarageReleaseMultiyear$'
```

The second operator uses a separate disposable instance and blob store. They run the same [operator runbook](../../src/content/docs/en/advanced/garage-operations.mdx) or run the following verification command with their copy of the bundle and a disposable PostgreSQL server.

```sh
HOMEBOX_GARAGE_RELEASE_FIXTURE_IN="$bundle" mise exec -- go -C backend test -count=1 -v ./internal/core/services \
  -run '^TestGarageReleaseOperatorRestore$'
```

The restore check verifies the original blob, isolation, cost totals, redacted bytes, reminder pause, no replay at resume and exactly one new reminder across two passes. The two commands ran successfully on the published integration rehearsal before the same-timestamp energy regression was added. The M14 v15 SQLite energy timestamp fix is required to pass the expanded restore and a mixed restored/new energy timeline. The independent second-operator execution remains a release gate.

## Historical build inputs

The [fixture runner](../../../.github/scripts/upgrade-test/garage-history.py) builds each pinned historical revision from a Git archive. It needs Go, Python 3.12 or newer, and Docker with `postgres:17-alpine` already available locally. All processes bind to loopback, and PostgreSQL uses freshly created disposable containers. Each source gets matching synthetic records through the historical REST API. The fixture records two users in separate collections, one inventory item, one completed maintenance entry, and one attachment. It verifies the original bytes and collection isolation and checks that the source-created logical ZIP contains the maintenance record and attachment.

```sh
history_root=$(mktemp -d)
mise exec -- python .github/scripts/upgrade-test/garage-history.py prepare "$history_root/fixtures"
```

Each checkpoint and engine gets its own directory with a SQLite backup or a PostgreSQL custom dump, a paired `blobs` directory, a `collection.zip` from the historical exporter, and a `manifest.json`. The manifest records the exact source commit, engine, migration, logical archive schema and checksum, and the fixture identities. The runner writes it after starting the historical binary against an independent copy and rechecking the records, attachment bytes, collection isolation and migration version.

The runner reopens each checkpoint with its originating build before using the outputs in the release matrix. The v1, v2 and v8 files are created by the historical exporter and validated before the candidate starts.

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

For the full-scale baseline, use a quiet host with the settled release candidate. Record CPU, RAM, available CPUs, Go and database versions, and storage type. Use `HOMEBOX_GARAGE_PERF=full` and a generous Go test timeout for fixture creation. The full fixture writes 100 vehicles, 10,000 service visits and 50,000 readings through the service layer. It builds an archive, streams it into a separate store, restores the records, and verifies all three counts. Capture process peak RSS with the platform’s `time` tool on the compiled test binary. The built-in measurement reports median and maximum elapsed time, driver statement attempts, total Go allocations per operation, and the change in live heap after GC.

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

## Full-size performance and sizing

The measured history contains 100 vehicles, 10,000 service visits and 50,000 readings in one collection. Each vehicle has a main distance counter and a rolling rule. This is the qualified history shape. Attachments are verified separately in the restore fixture. Use the archive limits in the runbook to size collections dominated by scans, photos or other attachments. The limits also cap single-row and table JSON size, ZIP metadata, expanded bytes and total rows.

The published M14 rehearsal with the M13 batching changes used the Apple M5 Max, 64 GiB RAM, local filesystem, Go 1.27.5 and the local PostgreSQL 17.12 container. Other milestone checks shared the machine. Record changes in hardware or load when comparing elapsed time. The figures include application and SQL execution and exclude browser rendering.

| Operation | SQLite median | SQL per operation | Regression ceilings for this workload |
| --- | ---: | ---: | --- |
| Garage list, 100 vehicles | 0.79 ms | 4 | 5 statements, 500 ms, 2 MiB allocated |
| Maintenance first page, 5 vehicles from the fleet | 139 ms | 26 | 32 statements, 3 s, 32 MiB allocated |
| Vehicle, schedules and service history detail | 160 ms | 56 | 64 statements, 2 s, 16 MiB allocated |
| Two concurrent reading writes | 13 ms | 28 | 36 statements, 2 s, 24 MiB allocated |
| Reminder projection, 32 vehicles | 544 ms | 30 | 34 statements, 6 s, 160 MiB allocated |
| Daily reminder worker, 100 vehicles | 18.95 s | 3,928 | 4,700 statements, 90 s, 768 MiB allocated |

The SQLite logical archive was 3,496,019 bytes, with 1.86 s to export and 13.89 s to restore. Both databases restored the full workload in the initial measurement. The SQLite reminder projection went from 495 to 30 statements for a 32-vehicle page. The same operations with one vehicle used 4, 26 and 30 statements for Garage, Maintenance and reminder projection. The worker’s delivery bookkeeping still accounts for work per notice. Catalog applicability, wheel-condition evidence and usage-limited warranties can require extra reads for the affected records. The fixed query budget applies to the measured rolling-rule fleet. Shared projection queries split the page when its evidence exceeds the per-batch meter or service-history limit.

SQLite's highest sampled allocation was about 540 MB per daily run and its process peak RSS was about 254 MB. The check also allows up to 32 MiB in retained Go heap growth after GC per operation. Record archive bytes, largest entry, expanded sizes and PostgreSQL measurements on the settled candidate.
