# Inventory resource use

## API changes

`GET /api/v1/entities` and image search return page 1 of up to 50 entries by default. Provide a positive page and a pageSize from 1 through 500. Invalid values, including the old -1 sentinel, return HTTP 400. To read a complete collection, walk pages until the number of entries reaches total. A changing collection can change pagination. Check the IDs for duplicates and refresh if the total changes.

* `GET /api/v1/entities/ids` accepts the same filters and pagination. It returns ids and total without loading summary edges.
* `GET /api/v1/entities/selection` takes the same filters without pagination, plus optional repeated exclude UUIDs. The image equivalent is `POST /api/v1/entities/search/image/selection` with multipart file and optional roi. Both return an array of id, archived and isLocation. They resolve all matches at once, so memory still scales with the selection. The client verifies the visible IDs and total, then retains the explicit selection across deselection. Every mutation still goes through the existing authorized write API.
* CSV download emits records as they are encoded. The entity graph is still held for parent references, physical location paths and custom header discovery. Discard incomplete transfers.

## Resource bounds

The server runs at most two password computations concurrently. At the default cost, two active Argon2 jobs use around 128 MiB before runtime overhead. Queued requests can cancel. The limiter does not change password strength or replace request rate limits.

Thumbnails use scaled JPEG decoding when the source permits, then bilinear scaling and EXIF correction. The source dimension and byte limits still apply. Progressive JPEGs may require full coefficient storage. Each repository retains up to 32 compressed thumbnails of up to 128 KiB each. Cache keys include collection, immutable storage key and thumbnail configuration. Original files and attachment lifecycles are independent.

The dashboard statistics cache holds at most 128 collections for five seconds. Same-collection reads share a query. Ent writes affecting statistics invalidate the cache after success or transaction commit. Other servers, raw SQL and time-based warranty changes can take up to five seconds to appear. Prices are grouped in SQL and summed with the same precise arithmetic as item listings.

## SQLite index experiment

Using a private in-memory copy of a synthetic SQLite inventory, expand 1,018 entities tenfold with distinct IDs. Archive every thirteenth row, assign purchase prices in 300 repeating steps and set a distinct estimate on every fifth row. Run ANALYZE after each index change. Compare EXPLAIN QUERY PLAN and the median process CPU time of 31 repeated reads with Python sqlite3, including result iteration. The machine was shared with builds, so the numbers are indicative. These are isolated SQL measurements, not endpoint latencies.

| Query | Original | With final indexes |
| --- | ---: | ---: |
| First 25 unarchived items ordered by lower(name), id | 16.74 ms | 0.045 ms |
| Owned item counts grouped by price and estimate, 2,087 groups | 14.42 ms | 10.19 ms |

The group/name index removed the temporary order B-tree. A narrow price index removed the temporary grouping B-tree but took 17.83 ms on this mixed fixture. Adding the item type, disposition and sale date let SQLite use a covering index. PostgreSQL uses INCLUDE for those columns. The measurements are SQLite-only. Both indexes add storage and write costs.

## Natural name ordering and lightweight reads

The current list uses natural name ordering. Migration 20261231000059 adds separate ascending and descending indexes because the ID tie-break always sorts ascending. PostgreSQL indexes a database function. SQLite stores the key in a regular column that the application updates through triggers. Generic SQLite readers can still query, back up, and check the database. Inserts and statements that update an entity name need the application's SQLite driver so the trigger can call hb_natural.

The alphabetical rail uses a single filtered count request for the total and the number of names below the boundary. The maintenance picker walks bounded pages of IDs, names, asset IDs and displayed locations. Location pages share the placement calculation for direct and descendant counts. Location detail reads with at most 500 matches can reuse a single placement result for the page, count and exact price total within a database snapshot.
