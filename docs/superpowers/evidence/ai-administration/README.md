# AI administration compatibility measurements

The baseline used the tree from PR #1569, merged as `fa471d1d4`. All provider traffic used synthetic fixtures. No external keys or real inventory were used.

## Linux build

Go 1.27.5, linux/amd64, CGO disabled, stripped with `-ldflags='-s -w'`. The comparison excludes generated frontend assets. The final measurement used a Go overlay limiting the public embed to its tracked placeholder.

| Build | Bytes |
| --- | ---: |
| #1569 | 185,131,168 |
| Baseline with Bifrost Core v1.22.0 imported | 191,791,264 |
| Managed implementation | 212,422,919 |

The managed build is about 14.7% larger than the original. Both the dependency and the application changes contribute to this increase.

## Search fixtures

Run `go test -count=3 -v -run '^TestExperimentalBenchmark$' ./internal/data/search` from the backend directory. Each strategy receives nine synthetic queries. The baseline column records one run and the updated column takes the median of three run-level p95 values. The fixture exercises the existing rankings and does not measure external provider latency. Machine load varied. A separate concurrent build run recorded a 199 ms outlier in late fusion. These small samples do not establish latency parity.

| Strategy | Baseline p95 ms | Updated median p95 ms |
| --- | ---: | ---: |
| baseline | 0.507 | 0.786 |
| lexical | 0.764 | 1.034 |
| rrf-text-only | 0.434 | 0.983 |
| rrf+rerank | 0.844 | 1.313 |
| image-only | 0.674 | 1.106 |
| late-fusion | 0.860 | 0.999 |
| joint-only | 0.832 | 0.896 |
| rrf+joint | 0.842 | 0.705 |

## Release checks

- Run the AI, search, Decisions, capture and guarded HTTP Go suites with the race detector. Set `TEST_POSTGRES_URL` for isolated PostgreSQL fixtures. The PostgreSQL test role needs permission to create temporary databases.
- Run `TestManagedInvoiceConsent` for preview invalidation, unrelated revision stability and duplicate submission. Run `TestGenerationSwitch` for equal-dimensional changes and rollback after deletion. Run `TestCatalogScheduleAndRotation` for credential changes while listing is in flight.
- Run the Playwright specifications for AI settings, tag suggestions and search index progress. The UI fixtures substitute provider responses and owner grants. The Go HTTP tests exercise real session and permission middleware.
- Inspect [owner connections](owner-connections.png), [mobile assignments](tag-assignment.png) and [reviewing selected tags](review-selected-tags.png). Roll out to one collection following the [operator guide](../../../src/content/docs/en/quick-start/configure/ai.mdx) before increasing scope.
