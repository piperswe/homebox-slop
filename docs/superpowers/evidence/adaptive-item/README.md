# Adaptive item pilot evidence

The [delivery log](../../plans/adaptive-item-handoff.md) records database, retry, access and rollback checks. The [test manifest](../../../../frontend/test/e2e/adaptive-coverage.json) maps all 38 stories and 18 acceptance scenarios to named tests. The manifest checks registration. Execution results are recorded separately.

## Overview timing

Local Chromium with fresh browser contexts, service workers blocked and equivalent synthetic items on separate SQLite databases. The M0 build and the opt-in build at 533507293 alternated first position over 30 runs per row. Cold means the first navigation. Warm means a second navigation in the same context. Each cell is p95 in milliseconds. The vehicle reference uses the slower of the Garage and inventory pages for each column.

| Width | Item | M0 cold | Pilot cold | M0 warm | Pilot warm | Cached tab | Above 10% |
|---|---|---:|---:|---:|---:|---:|---|
| 390 | ordinary | 367 | 337 | 244 | 254 | 50 | Neither |
| 390 | vehicle | 244 | 279 | 187 | 195 | 52 | cold |
| 390 | cable | 206 | 248 | 146 | 163 | 39 | cold, warm |
| 1280 | ordinary | 269 | 285 | 195 | 204 | 48 | Neither |
| 1280 | vehicle | 254 | 267 | 182 | 191 | 39 | Neither |
| 1280 | cable | 245 | 300 | 185 | 201 | 40 | cold |

The navigation probe waited for a selected tab, heading and fixture name. This approximates first usable content and does not time every secondary card. Cached activation measured a second click on Files or Attachments through selection and the following animation frame. Other local checks ran during sampling. These are workstation measurements, with no network shaping or physical device validation.

## Request counts and release decision

A separate cold 1280 px load through network idle plus 800 ms counted requests to API paths containing the item UUID. The second pair includes all API traffic, including session and inventory synchronization.

| Page | M0 item | Pilot item | M0 total | Pilot total |
|---|---:|---:|---:|---:|
| Ordinary | 12 | 11 | 58 | 55 |
| Vehicle from Inventory | 12 | 2 | 58 | 44 |
| Vehicle from Garage | 19 | 2 | 57 | 44 |
| Cable | 13 | 11 | 59 | 57 |

The first comparison showed slower opens despite the lower request count. The integrated build starts the scoped context request during setup and delays the vehicle workspace until a relevant tab opens. Vehicle Overview now requests only context and path for the item. Cable Overview uses the summary profile without test history. Ordinary items and cables still load meter, ownership and equipment data to decide which inherited tabs apply. Profile that work and client startup on an idle runner before widening the pilot. Cached tab activation met 200 ms throughout. Overview exceeded the proposed 10% budget in the rows marked above. Keep legacy as default.

## Screenshots

These Chromium captures use synthetic fixtures. Overview comparisons are from the timing builds. The individual sections and editors were captured during integration.

### Before

- [ordinary baseline](ordinary-baseline.png)
- [vehicle baseline](vehicle-baseline.png)
- [vehicle garage](vehicle-garage.png)
- [cable baseline](cable-baseline.png)

### Overview

- [ordinary adaptive](ordinary-adaptive.png)
- [vehicle adaptive](vehicle-adaptive.png)
- [cable adaptive](cable-adaptive.png)
- [390 vehicle Overview](390-vehicle-Overview.png)
- [390 cable Overview](390-cable-Overview.png)

### Vehicle

- [Service](Service.png)
- [Issues](Issues.png)
- [Equipment](Equipment.png)
- [Usage](Usage.png)
- [Ownership](Ownership.png)
- [Files](Files.png)
- [More](More.png)
- [1280 vehicle Edit](1280-vehicle-Edit.png)

### Cable

- [1280 cable Specifications](1280-cable-Specifications.png)
- [1280 cable Testing](1280-cable-Testing.png)
- [1280 cable Compatibility](1280-cable-Compatibility.png)
- [1280 cable Files](1280-cable-Files.png)
- [1280 cable Edit](1280-cable-Edit.png)
