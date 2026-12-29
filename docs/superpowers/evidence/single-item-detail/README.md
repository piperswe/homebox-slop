# Legacy detail cutover evidence

The cleanup follows the [approved plan](../../plans/2026-12-28-remove-legacy-detail.md). The same item URL and editor now serve ordinary inventory, vehicles and cables.

## Screenshots

| Item | Desktop | Phone |
| --- | --- | --- |
| Inventory | [Overview](1280-ordinary-Overview.png) | [Overview](390-ordinary-Overview.png) |
| Vehicle | [Overview](1280-vehicle-Overview.png) | [Overview](390-vehicle-Overview.png) |
| Cable | [Overview](1280-cable-Overview.png) | [Overview](390-cable-Overview.png) |

These screenshots use synthetic items in a local production build.

## Rollback rehearsal

On a disposable SQLite database under a subpath, the deployed release created a vehicle and a cable, the cleanup build edited both, and the prior release read back the saved names. The prior release with `HBOX_ADAPTIVE_ITEM_DETAIL=true` served the scoped drafts. With legacy forced, it returned 404 for the new draft endpoint and opened the old Garage URL. The database was reused across all four runs.

## Production cutover

The preceding image was `ghcr.io/piperswe/homebox-slop@sha256:57a8b2130059f1107d081d286f98916604e856e6e4104a48e917d014350fdb5f` from `c602dd03d34334a985b73f92635204545d0e7418`. Restic snapshot `d9569e11` included the attachment data and a SQLite snapshot. Litestream was configured to replicate SQLite to S3. The owner confirmed continuous backups and a configuration backup. The merge starts the normal publish and deploy workflows.
