# Cable Library search benchmark

Run from the backend directory with HOMEBOX_TEST_GARAGE_POSTGRES_DSN set to a disposable PostgreSQL test database. Confirm both database subtests execute.

```sh
HOMEBOX_CABLE_BENCHMARK=1 go test ./internal/core/services -run '^TestCableLibrarySearch$' -count=1 -v
```

On an Apple M5 Max running macOS arm64 and Go 1.27.5, the fixture used 10,000 items including 3,000 profiles. The query required two USB-C ends and a marker declaration of at least 40 Gbit/s. It returned 1,500 eligible items with a page size of 50 and ranking disabled.

| Engine | p95 over 20 searches | Mean bytes allocated per search |
| --- | ---: | ---: |
| SQLite | 75.78 ms | 33,369,043 |
| PostgreSQL 17 | 90.37 ms | 40,170,582 |

The test times repository calls after setup and ANALYZE. Allocation measures the process-wide change in Go TotalAlloc divided by 20. It does not measure peak resident memory. Filtering and sorting include candidates beyond the returned page, so broad searches can allocate more.

The test explains the candidate predicate separately from loading related records. SQLite scanned sqlite_autoindex_cable_profiles_1 and probed cable_assertions_1 by profile ID for EXISTS. PostgreSQL used a merge semi join on profile ID with index scans of cable_profiles_pkey and cable_assertions_1, filtering assertions by group, property, current status and numeric threshold. Plans may vary with data distribution.
