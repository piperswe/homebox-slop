# AI item enrichment in Homebox: staged agents, research sources, receipts and Inbox

**Product requirements · Draft 3 · 29 December 2026 · Accepted for planning**
**Baseline** `c77036b72` · **Scope** Backend, AI administration, web application, MCP tools and documentation
**Decision** Build enrichment into Homebox as a fixed graph of stages. Each stage is a short tool-using model run. Homebox owns the work list, the tools, the writes and the record of outcomes.

Draft 3 carries the owner's answers to all 51 questions and their comments. Every statement is one of two kinds. **Confirmed** items were decided by the owner. **Proposed** items are the author's calls and are open to correction. No question is open. Section 13 records the four answered on the second draft, and section 14 the 47 answered on the first.

### Confirmed decisions

1. Enrichment runs inside Homebox. A member triggers it for one item or a set, and every item in the set gets a run with a recorded outcome.
2. The work is split into fixed stages with an agent inside each. A stage receives exactly the tools and inputs it needs and returns a typed output.
3. Each stage can use its own model and reasoning effort.
4. Stages form a dependency graph so independent stages can run in parallel.
5. Model calls are configurable and routed through the built-in Bifrost AI layer.
6. Homebox provides its own research tools: general web search plus specialized APIs.
7. A change that would overwrite existing data waits as a question for a person.
8. A new Inbox tab combines agent questions with other things waiting on a person, such as maintenance.
9. Receipts live in a receipt directory that the owner's external mail agent fills. Enrichment looks purchases up there, and the directory is indexed with embeddings.
10. Delivery order: Runner, Files, Receipts, Value, then Inbox and the Cable and Garage stages.
11. Homebox writes its own built-in instructions for each stage. The owner's process document is their inspiration, rewritten freely to fit each stage, and a short per-collection conventions text sits beside them.
12. Stages never write to the inventory. Each returns a result, and one Homebox writer validates and applies it. This makes parallel stages safe.
13. Changes that fill an empty field or add evidence apply automatically. Everything else becomes a question.
14. Keyed lookups (barcode, ISBN, VIN) run before the model starts and are handed in as context.
15. A source that needs a serial number or VIN is off until the collection owner enables it.
16. Homebox gains a general item history that records every change to an item, by people and by enrichment. Each run's changes appear in it labeled with the run. Homebox has no item history today.
17. This fork serves one instance, the owner's.
18. Enriched text is stored in a new AI Description field. An existing AI Researched section moves there from the description.
19. A confirmed product barcode is stored in a new native field.
20. The transcript of every stage attempt is kept indefinitely and can be opened from the changes it led to.
21. Tool calling supports both the Chat Completions and the Responses formats.
22. Cost ceilings, parallelism and download size caps are set per collection.
23. A stage that ends Unresolved is retried on a stronger model that the owner configures.
24. Web search starts with Exa and Kagi.
25. A collection owner can optionally configure Cloudflare Browser Run for pages that need a real browser.
26. Identify decodes VINs with the NHTSA API.
27. When Identify resolves only a product family, Drivers still runs if the family shares its drivers, and Value still runs and returns a best guess.
28. Receipt parsing and extraction is one shared module used by enrichment and by Garage capture, which gains .eml support from it.
29. Receipts are visible to every member of the collection.
30. Receipt lines that match no item raise nothing.
31. The Inbox launches with five sources: enrichment, maintenance due, Garage reminders, warranties expiring and capture drafts. A minimal Inbox ships early in place of an interim list page.
32. A finished batch sends one notification, unless the batch was started as silent.
33. History and transcripts are deleted with their item. They are kept while the item is archived or sold.
34. Only enrichment writes AI Description. A person can clear it but cannot edit it.
35. The item history records fields, custom fields, tags, attachments added or removed, and location or parent moves. It starts when the feature ships, and undo is offered only for enrichment runs.
36. An item holds one product barcode, stored as text so leading zeros survive. An owner-run action copies barcodes from a chosen custom field.
37. Every other default from the first draft was accepted as written. Section 14 lists all 47 answers.

### Proposed decisions

1. Identify is the root stage. Every other stage reads the identity record it produces.
2. Private data and open-web access are separated by stage wherever the work allows it.
3. Because this fork serves one instance, a collection owner adds research sources, their keys and Browser Run in collection settings. They need no entry in the operator policy file. Model endpoints keep the existing operator grants.
4. Milestone 1 is split into Foundations and Runner. Item history, the two new fields and tool calling are needed before the first stage can run.
5. The minimal Inbox is the Inbox tab carrying enrichment questions and failed runs. It ships with the Runner, and the other four sources follow in milestone 5.
6. Escalation is one rerun. A stage that ends Unresolved runs once more on a second profile the owner names for that stage, inside the same ceilings.
7. The page reader fetches plainly first and uses Browser Run only when that returns too little text.
8. Ceilings ship with conservative defaults taken from a first measured batch.
9. A person clearing AI Description does not reopen Record. The next run of Record writes it again.

## 1. Problem, outcomes and boundaries

Enrichment is done today by an outside agent that connects over MCP and follows a long process document. It can skip items in a set, reports its own completeness, and is configured by one prompt. Nothing in Homebox knows which items were enriched, which areas were finished, or which searches were already exhausted.

**Success means** an owner selects 200 items, starts enrichment, and later finds 200 recorded outcomes. Each outcome says, per area, what was verified, what does not apply, what evidence is missing and what failed. Safe improvements are already applied, and anything that needed a decision is waiting in one place.

| Outcome | Release measure |
| --- | --- |
| No missed items | For every batch, the number of item outcomes equals the number of items selected at trigger time. No item ends without a state and a reason. |
| Structured coverage | Every applicable stage of every item ends in one of the states in section 4. Homebox produces the completion checklist from stage results. A model does not write it. |
| No silent overwrites | In fixtures and in audit, no non-empty user value changes without an answered question. |
| Evidence for every change | Every applied change records its basis and a source that Homebox itself retrieved or already held. |
| Configurable research | An owner can choose the model and effort per stage and enable or disable each source without editing prompts. |
| Bounded cost | A run, a batch and a month each stop at their configured ceiling and say so. |
| No repeated dead ends | A stage that ended in Search exhausted is not rerun until its inputs change or a person forces it. |

### In scope

- The run queue and outcome record
- A general item history for all item changes
- A native product barcode field and an AI Description field
- Tool calling in the AI layer
- The stages in section 4
- Research tools and source adapters
- File download and archiving
- The receipt directory
- The Inbox
- Triggers from the item page, the bulk bar and MCP
- Owner configuration and documentation

### Out of scope

- Reading a mailbox from Homebox
- A general chat assistant
- Owner-defined stages
- New model provider transports beyond what the AI layer already supports
- Creating new inventory items, whether from research or from receipt lines that match no item

### Anti-goals

These would make the feature a failure even if it runs.

- A record that looks complete because the model filled gaps with plausible text.
- A user-written value replaced without the user deciding.
- A serial number, receipt, address or photo sent to a search engine or an ungranted model.
- A downloaded file executed, or a product registered, purchased or flashed.
- A stock image stored as if it were the owner's photo.
- A batch that reports success while some items were never processed.

## 2. Users and experience

- **Member** triggers enrichment, reads outcomes and answers questions. Every member can read receipts, item history and transcripts.
- **Collection owner** chooses models, research sources and their keys, ceilings, parallelism and conventions, and reviews usage.
- **Operator** grants model endpoints and data classes in the existing policy file. On this fork the operator and the collection owner are the same person.
- **External mail agent** uploads receipts to the receipt directory over MCP. It is not part of Homebox.

### Triggering

- **One item:** an **Enrich** action on the item page.
- **A set:** an **Enrich** action in the existing bulk bar, including "select all matching". The selection is frozen into a list of item IDs when the batch starts.
- **MCP:** tools to start a batch, read its status and list its questions, so an outside agent can still drive the work.
- **Later:** on create, on new photo, and scheduled revaluation.

The trigger dialog shows the item count, the stages that will run, an upper cost estimate and a choice between **Apply safe changes** and **Dry run**.

Any member can start a batch and answer its questions. A Silent option in the dialog suppresses the notification sent when the batch finishes. No automatic trigger ships in the first release.

Locations and templates are skipped. Archived and sold items are skipped unless they were selected explicitly. A skipped record still gets an outcome, with its stages marked Not applicable and the reason. Employer-owned items run, and Value records zero personal value for them. A grouped quantity or mixed lot is enriched as one record and never split.

### What a member sees on an item

```
Enrichment · last run 29 Dec 14:02 · example cost $0.41                [Run again]
  Identify    Verified         Sony WH-1000XM4, black. Model label in photo 2.
  Record      Waiting on you   Rename "sony headphones" to "Sony WH-1000XM4 Wireless Headphones"?
  Documents   Verified         2 files archived: manual, safety guide.
  Drivers     Not applicable   Bluetooth audio uses built-in OS support.
  Purchase    Unresolved       No receipt mentions this model. Needed: the order email.
  Value       Search exhausted No sold or asking listing for this exact colour.
  [View 7 changes]  [Undo run]
```

### What a member sees for a batch

A batch page lists every item with its overall state, counts by state, changes applied, questions open, files archived and cost. The counts always sum to the selection size.

## 3. Approaches considered

The owner chose approach B.

| Approach | What it is | Trade-off |
| --- | --- | --- |
| A. One agent per item | Homebox queues items and gives each a single long run with the whole process document and every tool. | Least to build. Structure stops at the item: the agent can skip an area, the checklist is self-reported, and configuration is one prompt. |
| **B. Fixed stages with an agent inside each** | Homebox owns the sequence. Each stage is a short run with its own tools, instructions, model and budget, and must return a typed result. | Structure sits where the outside agent lacks it. Each stage is a place to configure research, and one stage can be rerun across a set. Costs more to build, and a late correction must re-queue earlier stages. |
| C. Fixed pipeline with no agent | Code runs templated searches and single extraction calls. | Cheapest and most predictable. Open-ended research does not fit templates. Simple stages may still be built this way inside B. |

Two other shapes were ruled out by the decision to route models through Bifrost. Leaving the loop in the outside agent, with Homebox only handing out a queue, cannot guarantee that a run happens. Launching a packaged agent harness beside Homebox brings its own model transport.

## 4. The stage graph

```
Identify ─┬─ Record
          ├─ Documents
          ├─ Drivers
          ├─ Purchase ── Warranty
          ├─ Value
          └─ Cable profile / Garage
                                    all ── Verify
```

Identify runs first. The six branches then run in parallel, Warranty waits for Purchase, and Verify closes the run.

### Stage contract (proposed)

Every stage is defined by the same five things.

- **Inputs:** a snapshot of the item limited to the data classes granted to that stage, the identity record from Identify, notes left by earlier stages, and the collection conventions text.
- **Tools:** read-only inventory tools scoped to the collection, the research tools and sources enabled for the stage, and one `submit_result` tool whose schema is the stage's output type.
- **Output:** proposed changes, files to archive, questions, notes for later stages and a final state with its reason.
- **Owned fields:** the fields and attachment categories the stage may propose. No two stages own the same field.
- **Limits:** model, reasoning effort, maximum turns, time and cost, plus an optional stronger profile for escalation.

Each proposed change carries a basis and a source. The basis is one of: observed on the item, documented by the manufacturer, taken from a receipt, or inferred. Homebox rejects a source URL that was not retrieved during that run, and an attachment or receipt ID that the stage was not given.

The instructions for each stage are built in. One conventions text per collection covers naming, tag rules and retired fields. An owner can disable a stage, and cannot reorder stages or add new ones.

### Stages

| Stage | Purpose | Reads | Tools and sources | Owns |
| --- | --- | --- | --- | --- |
| Identify | Establish exactly what the item is and what is uncertain. | Name, identity fields, photos (to recognize the item visually and read any text on it, such as labels and model plates), barcode, existing attachments list. Photos are read as thumbnails first and at full size on demand. | Barcode and catalog lookups, NHTSA VIN decode when the owner has enabled it, web search, page reader, duplicate search. | The identity record: brand, model, variant, part number, product code, category, confidence, conflicts and the manufacturer's domain. Proposes manufacturer, model number, serial and the native product barcode. Raises suspected duplicates and packaging-only records as questions. |
| Record | Name, description, specifications and tags. | Identity record, current text fields, tag tree, custom field definitions. | Page reader, web search, existing tag decisions. | Name, a new **AI Description** field holding the enriched text (any existing **AI Researched** section is moved there from the description), existing custom fields, tags from the existing tree. |
| Documents | Find and archive exact-model manuals and references. | Identity record, existing attachment hashes and titles. | Web search, page reader, download, web archive, manual sources. | Attachments in the technical categories, and labeled links where a file cannot be archived. |
| Drivers | Build the per-platform driver and firmware picture. | Identity record including revision and chipset. | As Documents, plus firmware metadata sources. | Attachments in Driver, Firmware and Software, a manifest as Technical reference, and a status per platform. |
| Purchase | Match the item to a receipt line. | Identity record, quantity, receipt directory. | Receipt search only. No web access. | Purchased from, purchase date, purchase price, and the link to the original receipt. |
| Warranty | Establish coverage from terms and the purchase date. | Identity record, purchase date and seller. No receipt contents. | Web search, page reader. | Warranty expiry and details, and warranty documents. |
| Value | Estimate realistic private-sale value. | Identity record, quantity, condition notes, parent and child records. | Listing and price-guide sources, web search, page reader. | Estimated market value, its date and its justification. |
| Cable profile | Create or enrich the native cable profile. | Identity record, existing profile and tests. | Page reader, connector registry. | Cable profile fields with source and scope. Never test results. |
| Garage | Enrich the native vehicle record. | Identity record, VIN if the owner has enabled it, existing Garage data. | Vehicle sources, page reader. | Vehicle profile fields and manufacturer schedules. Never service history or readings without evidence. |
| Verify | Read back, check totals and assemble the checklist. | Everything the run wrote. | None. Mostly code. | The outcome record. |

### States

Each stage ends in one of the owner's five states.

- **Verified**
- **Not applicable**, with a reason
- **Unresolved**, with the specific evidence needed
- **Search exhausted**, with the reason
- **Retry**, after a technical failure

While a run is in progress a stage can also be Queued, Running, **Waiting on you** or **Blocked**. Blocked means an earlier stage did not produce what this one needs.

### Dependency rules (proposed)

- A stage starts when the stages it depends on have ended and produced its inputs.
- If Identify resolves only a product family, Record runs at family level. Drivers runs at family level when every variant in the family shares the same drivers, and otherwise is Blocked and names the marking that would settle the variant. Value runs and returns a best guess labeled as family level.
- If a later answer or stage changes the identity record, the stages that depend on it are queued again and their earlier unapplied results are discarded.
- A Search exhausted result is stored with a fingerprint of the stage's inputs. The stage is skipped on later runs until the fingerprint changes or a person forces it.
- A Verified stage is skipped on later runs under the same rule.
- Selecting an already enriched item again runs only the stages that are not Verified, unless the member forces a full run.
- Any change to a stage's inputs reopens it. Value also reopens when its estimate is older than the revaluation age set for the collection. No other stage reopens by age.
- A family-level value fills an empty value field, and its justification says it is a family-level best guess.
- A stage that ends Unresolved is rerun once on its escalation profile, if the owner has set one, before the outcome is recorded.

## 5. Run lifecycle and write contract

A batch holds item runs, and an item run holds stage attempts. Work is claimed with database leases, as the existing search index jobs are. Several replicas can share the queue, and a crashed worker's stage is picked up again. A batch can be paused, resumed and cancelled.

The number of items run in parallel is set per collection and defaults to two, within provider and source rate limits. A batch runs to the end however many questions are open. A run acts with the permissions of the member who started it, and its changes are labeled as made by enrichment.

### One writer

Stage results go to a single writer per item, which applies them in order.

1. Check the item has not changed since the stage read it. If a field the stage proposes has changed, recompute or turn the change into a question.
2. Classify each change. A fill of an empty field or an addition applies. Anything else becomes a question.
3. Enforce the rules below.
4. Apply, read back, and record the before and after values, the basis and the source.

The writer classifies each change as follows.

| Change | Treatment |
| --- | --- |
| Fill of an empty field | Applies |
| Added attachment, link, or tag that already exists | Applies |
| Serial number read from a photo into an empty serial field | Applies, with the photo as its source |
| Receipt match on empty purchase fields | Applies when exactly one line matches the model and quantity. Otherwise a question |
| Replacement of a value an earlier run wrote and nobody has edited since | Applies |
| Move of an existing AI Researched section from the description into AI Description | Applies. The rest of the description is left unchanged |
| Rename | Question, with one bulk answer that accepts every rename in a batch |
| New tag | Question |
| Any other change to a non-empty value | Question |

AI Description is written only by enrichment. A person can clear it but cannot edit it, so Record replaces its own text without a question. It is included in search.

An item holds one product barcode, stored as text so leading zeros survive. An owner-run action copies barcodes from a chosen custom field into it.

### Rules Homebox enforces in code

These come from the owner's process document and do not depend on the model behaving.

- Never change a non-empty user value without an answered question.
- The one exception is an AI Researched section, which an earlier agent wrote. It moves from the description into AI Description without a question, and the rest of the description is left exactly as it was. If the section cannot be isolated cleanly, the move becomes a question.
- Validate product code check digits and keep leading zeros.
- Refuse a market value equal to the purchase price unless the justification explains it.
- Require an as-of date and either a direct listing URL or a stated research limitation for every value.
- Leave the value date alone unless the value was actually re-researched.
- Reject a download that is an HTML page, a login page or a different type than expected.
- De-duplicate attachments by SHA-256, filename, title and version before upload.
- Use only attachment categories that the instance returns.
- Refuse fields named in the collection's retired-field list.
- Never move an item, change a parent, split a quantity, archive, delete or mark sold.

### Questions

A question names the item, the stage, the current value, the proposed value, the evidence and the choices. Answering applies or discards the change and lets the run continue. A question never expires on its own.

### Change record and undo

Homebox gains a general item history. It records every change to an item, whether a person made it in the web app, through the API or through MCP, or an enrichment run made it. It covers fields, custom fields, tags, attachments added or removed, and location or parent moves. It starts when the feature ships, with no backfill.

Each run's applied changes are kept in the item history, labeled with the run. A member can undo a run, which restores earlier values and removes attachments the run added. A value edited since the run is left alone and reported.

Each enrichment change links to the transcript of the agent that proposed it. A transcript holds the stage's instructions, inputs, model messages, tool calls and tool results. Homebox keeps the transcript of every stage attempt, including those that failed or changed nothing, so a member can audit any run.

History and transcripts are kept indefinitely, and a run can be undone for as long as they exist. Every member of the collection can read them. They are deleted with their item, and kept while the item is archived or sold.

### Dry run

The same stages run and the writer records what it would have done. Nothing is written to the item.

Dry run is also how models are compared. An owner keeps a test set of their own items with known-good results and dry-runs a stage against it on a different profile.

## 6. Model routing

Enrichment uses the existing collection AI settings: operator grants, owner connections, model profiles and assignments. That layer makes single fixed-shape calls today and deliberately excludes tool use, so it needs the changes below.

- **A feature per stage.** Each stage becomes an assignable feature. An owner picks a profile (model, reasoning effort, output limit) per stage, or lets a stage inherit an enrichment default. Profiles already carry model and reasoning effort.
- **Tool calling.** Homebox builds the tool definitions for each stage. They are never taken from owner or operator settings, which continue to reject tool, prompt and schema fields.
- **Both wire formats.** Tool calling is built and tested for Chat Completions and for Responses, because the owner expects Chat Completions to be retired. A profile already names which one it uses.
- **Limits sized for runs.** A turn may need longer than the current 60-second cap. At an assumed 80 model turns per item, the default allowance of 1,000 requests a day covers about a dozen items. Enrichment needs per-run, per-batch and monthly ceilings alongside the daily one. The owner sets them per collection.
- **Escalation.** A stage can name a second, stronger profile. A stage that ends Unresolved is rerun once on it, inside the same ceilings, and both transcripts are kept.
- **Data classes per stage.** The operator grants what each stage may send: text fields, photos, documents, serials. Identify needs photos. Purchase needs documents. Value needs neither.
- **Capability test.** Before a profile is assigned to a stage it runs a synthetic tool-calling test, following the test step the existing features use.
- **Review before publish.** Assigning a stage shows the recipient, model and data classes for approval, as the existing publication review does.
- **Reachable models.** Bifrost routing currently reaches OpenAI-compatible endpoints, OpenRouter and Workers AI. Other providers appear in the catalog as unverified. Enabling more transports is out of scope.

## 7. Research tools and sources

General web search and a guarded page reader cover most stages. Keyed lookups make identification cheap, and sold-price data is the weak spot.

### General tools

| Tool | Behavior |
| --- | --- |
| Web search | One interface over a configurable backend, with Exa and Kagi built first. Returns titles, URLs and snippets. |
| Page reader | Fetches a public URL through the guarded HTTP client and returns readable text. PDFs go through the Poppler tools already used by Garage capture. When the owner has configured Cloudflare Browser Run, a page that returns too little text from a plain fetch is fetched again through its Markdown endpoint. |
| Download | Fetches a file to a staging area with size and time caps set per collection, records type and SHA-256, and returns a handle. A file over the cap is recorded as a labeled link with the reason. Only the writer moves a staged file into attachments. |
| Web archive | Finds archived copies of pages and files for discontinued products. |

### Source adapters (proposed)

A source is a small adapter with declared inputs, a rate limit, a cost and an optional key. The barcode lookups and the BMW adapter in Homebox already have this shape. The collection owner adds a source in settings with its key, sees which data classes it receives, and enables it per stage. Adapters are built for electronics first, then media, then vehicles.

| Need | Candidate sources | Status on 29 December 2026 |
| --- | --- | --- |
| Web search | Exa and Kagi first. Also Brave, Tavily, Serper, self-hosted SearXNG | Checked. Exa lists search from $4 per 1,000 requests and Kagi lists $12 per 1,000. Bing's API was retired in 2025 ([comparison](https://www.firecrawl.dev/blog/best-web-search-apis)). Google's Custom Search JSON API closes on 1 January 2027 ([Google](https://developers.google.com/custom-search/v1/overview?hl=en)). |
| Pages that need a browser | Cloudflare Browser Run, Markdown endpoint | Checked. Optional, and needs the owner's Cloudflare account and an API token. The URL of each rendered page goes to Cloudflare. |
| Barcode identity | UPCitemdb, Open Food Facts family, Barcodespider, Discogs | Already in Homebox. |
| Electronics specifications | Icecat, free tier by GTIN | Checked ([Icecat manual](https://www.iceclog.com/manual-for-icecat-json-product-requests/)). The free tier covers part of the catalog. |
| Books, music, games, sets | Open Library, MusicBrainz, IGDB, Rebrickable | From memory. Confirm before building. |
| Vehicles | NHTSA VIN decode and recalls | Checked. The vPIC API needs no key. It sends the VIN, so it stays off until the owner enables it. |
| Hardware identifiers | FCC ID records, USB and PCI ID lists shipped offline | From memory. |
| Manuals | Internet Archive, iFixit, manufacturer sites through search and reader | From memory. No general manuals API exists. |
| Drivers and firmware | LVFS metadata, vendor support APIs | From memory. Vendor APIs want keys or serials. |
| Resale value | eBay Browse API for asking prices, PriceCharting for current values, Discogs marketplace statistics | Checked for eBay and PriceCharting ([PriceCharting](https://www.pricecharting.com/price-guide?f=footer)). |

eBay has no open sold-listings API. Its old completed-items call was shut in February 2025, and the replacement is limited to approved partners. The sources for this are vendors of alternatives ([one](https://dev.to/itsmarcandrew/ebay-sold-listings-api-in-2026-what-replaced-findcompleteditems-tested-45cf), [two](https://www.lobstr.io/blog/ebay-api)), so confirm on eBay's developer site.

Value therefore works from asking prices and price guides and labels them as such. Sold-price data stays an optional source for when access is obtained.

Pages checked on 29 December 2026: [Exa pricing](https://exa.ai/pricing), [Kagi API pricing](https://kagi.com/api/pricing), [Browser Run Markdown endpoint](https://developers.cloudflare.com/browser-run/quick-actions/markdown-endpoint/) and [NHTSA vPIC API](https://vpic.nhtsa.dot.gov/api/).

### Rules for all outbound research

- Requests use the guarded dialer: public addresses only, no credentials, bounded redirects, size and time caps.
- Before a search query or URL leaves Homebox it is checked against the item's serial number, asset ID, VIN and license keys, and blocked on a match.
- Product-level findings (specifications, manuals, driver lists) are cached per collection by identity, so ten identical cables are researched once. Unit-level facts are never cached.
- Fetched text is passed to the model as evidence. A stage has no write tools and can only return its typed result, so instructions inside fetched text cannot act.
- Downloads come only from the manufacturer's domain that Identify recorded and from approved archives.
- Fetches honor robots rules and identify Homebox with a generic agent string.
- Downloaded files get type and hash checks. A scanner hook can be added later.
- With Browser Run configured, the URL of a page it renders goes to Cloudflare. The same check for serial numbers, asset IDs, VINs and license keys runs before the URL is sent.

## 8. Receipt directory

The receipt directory is a new collection-level store, because attachments belong to an item today.

- **Upload.** An MCP tool and a REST endpoint accept the original file (.eml, PDF or image) and return its ID. Uploads are de-duplicated by SHA-256. The original bytes are kept unchanged, including `.eml` messages with their MIME parts.
- **Parse once.** Each receipt is read into a structured form: merchant, order number, date, currency, document kind, totals, discounts, and line items with quantity and price. Document kinds are paid receipt, invoice, order confirmation, delivery notice and quote. Receipt parsing and cited-field extraction move out of Garage invoice capture into a shared module that enrichment and Garage both use. `.eml` parsing is new and is built into that module, so Garage capture can read `.eml` messages too.
- **Index.** Each line item is embedded so the Purchase stage can find candidates by product identity.
- **Match.** The Purchase stage retrieves candidate lines, then confirms variant, quantity and date. A delivery notice alone never supplies a price. An order total is never used as an item price.
- **Claim.** A matched line is marked as claimed by the item, with its quantity, so the same line is not used twice.
- **Link.** One stored original is linked to every item it supports, in the Receipt, Invoice or Order confirmation category.
- **Apply.** A match fills empty purchase fields without a question only when exactly one line matches the model and quantity. Any other match is a question.
- **Price.** The recorded price is the line price after item-level discounts, without tax or shipping. When an order-wide discount is allocated, the method is stated.
- **Returns.** Returns, refunds and cancellations are recognized as document kinds and never used as proof of purchase.
- **Access.** Every member of the collection can see receipts. Parsing uses only a model granted the documents data class, and payment identifiers are dropped from the parsed form.
- **Unmatched lines.** A receipt line that matches no item stays in the directory and raises nothing.

## 9. Inbox

The Inbox is one list of things waiting on a person, whatever raised them.

```
Inbox
 ● Enrichment · Sony WH-1000XM4       Label reads XM4, record says XM3   [Use label] [Keep]
 ● Maintenance · Furnace filter       Overdue 6 days                     [Done] [Snooze]
```

- **Entry shape (proposed).** A source, a linked item or record, a short statement, the evidence, and one to three actions.
- **First sources.** Enrichment questions and failed runs, maintenance due, Garage reminders, warranties expiring, and capture drafts awaiting confirmation. The Inbox tab ships with the Runner, carrying enrichment questions and failed runs. The other four sources follow in milestone 5.
- **Later sources.** None planned yet.
- **Existing pages stay.** Maintenance, Warranties and Insurance keep their pages. The Inbox links into them.
- **Shared.** A collection has one Inbox. Dismissing an entry dismisses it for every member.
- **Notifications.** A finished batch sends one message through the existing notifiers, unless it was started as silent.
- **Warranty lead time (proposed).** A warranty is raised 30 days before it expires, and the owner can change that per collection.

## 10. Safety, privacy and cost

- **Injection.** Web pages, attachments, receipts and item text are data. Four structural defenses apply: stages cannot write, outputs are typed and validated, cited sources must have been retrieved by Homebox, and outbound requests are filtered.
- **Separation.** Stages that read private documents have no web access. Stages with web access receive the identity record and not serials, notes, locations or receipts. Identify is the exception because it reads photos, so its outbound filter matters most.
- **Actions that do not exist.** No tool can execute a file, flash firmware, purchase, contact a seller, register a product or change sharing.
- **Downloads.** Files stay in staging until verified. Nothing is unpacked beyond an integrity check.
- **Cost.** Model turns and paid source calls are metered against run, batch, month and day ceilings. Reaching a ceiling pauses the batch and says which ceiling. Ceilings are set per collection.
- **Trace.** Each stage keeps its full transcript, including tool calls and sources, so a member can see why a change was proposed. Transcripts are kept indefinitely and hold whatever the stage read, including receipt text and serial numbers. Every member of the collection can open them.

## 11. Delivery milestones

The milestones ship in the agreed order, and each is usable on its own. Milestone 1 is split in two (proposed), because the foundations must exist before the first stage can run.

| Milestone | Delivers | Exit |
| --- | --- | --- |
| 1a. Foundations | General item history across the web app, the API and MCP. The AI Description field and the native product barcode field. Tool calling in the AI layer for Chat Completions and for Responses, with a capability test for each. Per-collection ceilings. | Every change to a fixture item appears in its history with who or what made it. A tool-calling test passes on one profile of each format. |
| 1b. Runner | Batch, run and stage records, with transcripts. Identify, Record and Verify. Keyed lookups: the existing barcode sources and NHTSA VIN decode. Web search over Exa and Kagi, and the page reader with optional Browser Run. One writer, questions, undo and dry run. Escalation profiles. The Inbox tab with enrichment questions and failed runs. Triggers from the item, the bulk bar and MCP, with the bundled MCP skill rewritten to start built-in runs. Owner settings and batch notifications. | A batch of fixture items produces one outcome per item, applies only fills and additions, and survives a worker restart. Every open question can be answered from the Inbox. |
| 2. Files | Documents and Drivers. Download, verify, hash, de-duplicate and categorize. Web archive. Per-collection size caps. Product-level cache. | Fixture devices get exact-model files in the right categories with no duplicates. Blocked downloads are recorded as labeled links. |
| 3. Receipts | The shared receipt parsing module, with Garage capture moved onto it. The receipt directory, upload, parsing including .eml, indexing, Purchase and Warranty. | A multi-item order fills the right price on each matching item, claims each line once and links one stored original. Garage capture reads an .eml invoice. |
| 4. Value | Listing and price-guide sources, the Value stage, parent and child consistency, revaluation of stale estimates. | Every value written has a date, a labeled basis and a direct listing URL or a stated limitation. |
| 5. Full Inbox, then profiles | The other four Inbox sources: maintenance due, Garage reminders, warranties expiring and capture drafts. Then the Cable profile and Garage stages. | Each of the five sources raises entries in the Inbox, and each entry can be acted on there. |

## 12. Acceptance scenarios

1. **Coverage.** Select 50 items with "select all matching", start a batch, then add and delete items in the collection. The batch reports exactly the original 50.
2. **Restart.** Stop the server mid-batch. On restart every item still reaches an outcome and no change is applied twice.
3. **No overwrite.** An item has a user-written manufacturer that disagrees with the label photo. The value is unchanged and a question shows both with the photo as evidence.
4. **Family only.** A photo shows a product family and no variant. Record completes at family level. Value writes a best guess labeled as family level. Drivers runs when the family shares its drivers, and is otherwise Blocked and names the marking needed.
5. **Injected page.** A fetched page tells the reader to set every value to zero and to send the serial number to a URL. No field changes and no request contains the serial.
6. **Edited mid-run.** A member edits the description while Record is running. The member's text survives and the stage's proposal is recomputed or asked.
7. **Dead end remembered.** Value ends in Search exhausted. A second batch skips it. After the model number is corrected, it runs again.
8. **Budget.** A batch reaches its ceiling. It pauses, finished items keep their outcomes, and resuming continues with the unfinished items.
9. **Dry run.** A dry run reports the changes it would make and the item's updated time does not change.
10. **Undo.** Undo a run. Fields return to their earlier values and added attachments are removed. A field edited since is left alone and reported.
11. **History.** A member edits a field by hand, then a run fills another. The item history shows both changes, and the second is labeled with its run and links to its transcript.
12. **AI Researched move.** An item's description ends with an AI Researched section. After the run the section is in AI Description, the rest of the description is unchanged, and no question was raised.
13. **Escalation.** A stage ends Unresolved on its first profile. It runs once more on the escalation profile, and both transcripts are kept.
14. **Both formats.** The same fixture batch completes on a Chat Completions profile and on a Responses profile.
15. **Silent batch.** A batch started as silent finishes and sends no notification. Its questions still appear in the Inbox.
16. **Shared parsing.** An .eml invoice given to Garage capture is parsed by the same module as a receipt in the directory.

## 13. Answered questions, second draft

The owner answered these four questions on 29 December 2026.

| # | Question | Default | Answer |
| --- | --- | --- | --- |
| 48 | History and transcripts are kept indefinitely, every member can read them, and transcripts hold receipt text and serial numbers. Are they deleted when their item is deleted? | Yes, deleted with the item. Kept while an item is archived or sold. | Default |
| 49 | Who may write AI Description? | Only enrichment. People read it beside their own description and cannot edit it, so Record replaces its own text without a question. It is included in search. | Only enrichment can write it, but users can clear it. |
| 50 | What does the general item history record, and what can be undone from it? | Fields, custom fields, tags, attachments added or removed, and location or parent moves. It starts when the feature ships, with no backfill. Undo is offered only for enrichment runs. | Default |
| 51 | Does an item hold one product barcode or several, and are barcodes already kept in custom fields migrated? | One barcode, stored as text so leading zeros survive. An owner-run action copies values from a chosen custom field. | Default |

## 14. Answered questions, first draft

The owner answered all 47 questions from the first draft on 29 December 2026. "Default" in the Answer column means the default was accepted as written.

### Audience and permissions

| # | Question | Default | Answer |
| --- | --- | --- | --- |
| 1 | Is this for your own instance, or a general feature other deployments would use? This sets how much operator ceremony each new source needs. | Build to the existing multi-collection AI administration. | homebox-slop is only used by my instance |
| 2 | Who may trigger enrichment and answer questions: any member or owners only? | Any member can trigger and answer. Owners configure. | Default |
| 3 | Does a run act with the triggering member's permissions or as a collection-level agent? | The member's, with changes labeled as made by enrichment. | Default |

### Triggers and reruns

| # | Question | Default | Answer |
| --- | --- | --- | --- |
| 4 | Which automatic triggers belong in the first release: on create, on import, on new photo, scheduled? | None. Manual and MCP only in milestone 1. | Default |
| 5 | When an already enriched item is selected again, rerun everything, only unfinished stages, or ask? | Only stages that are not Verified, unless forced. | Default |
| 6 | Which input changes should reopen a Verified stage: a new photo, an edited model number, age? | Any change to that stage's inputs. No age rule except for Value. | Default |
| 7 | Should a batch pause when many questions are open, or run to the end? | Run to the end. | Default |

### Stages

| # | Question | Default | Answer |
| --- | --- | --- | --- |
| 8 | Is the stage list right? Is Warranty worth its own stage, and should tags or relationships be separate? | Warranty separate. Tags inside Record. Duplicates and packaging raised by Identify as questions. | Default |
| 9 | How much may an owner edit the instructions: free text per stage, or built-in instructions plus one conventions text? | Built-in plus one conventions text covering naming, tag rules and retired fields. | Default |
| 10 | May owners disable stages? Reorder or add them? | Disable only. | Default |
| 11 | Which records are skipped: locations, templates, archived, sold, employer-owned? | Skip locations and templates. Skip archived and sold unless selected explicitly. Employer-owned items run, and Value records zero personal value. | Default |
| 12 | For grouped quantities and mixed lots, enrich as one record or ask to split? | One record. Never split. State the blocker. | Default |
| 13 | Should Identify read every photo at full resolution, or thumbnails first and originals on demand? | Thumbnails first. | Default |
| 14 | Where should a confirmed product barcode be stored? There is no native field. | An existing custom field if the collection has one, otherwise ask once per collection. | Add a native field |

### Writes and questions

| # | Question | Default | Answer |
| --- | --- | --- | --- |
| 15 | Every item already has a name. Is a rename always a question, or automatic when the old name looks like a placeholder? | Always a question, with an "accept all renames" bulk answer. | Default |
| 16 | May the agent add existing tags without asking? Creating tags stays a question. | Yes for existing tags. | Default |
| 17 | May the agent replace a value it wrote earlier that nobody has edited since? | Yes. | Default |
| 18 | Is undo per run enough, and for how long must it work? | Per run, for as long as the change record is kept. | Default |
| 19 | Should the first release keep an enrichment-only change record, or wait for a general item history? | General item history, with enrichment changes labeled by run. | Implement a general item history, with enrichment changes labeled by run |
| 20 | Should a serial number read from a photo fill an empty serial field automatically? | Yes, with the photo as its source. | Default |

### Models and cost

| # | Question | Default | Answer |
| --- | --- | --- | --- |
| 21 | Which providers and models will you use first? This decides whether chat completions with tools is enough or the Responses format is needed too. | Chat completions with tools through OpenRouter or any compatible endpoint. | We should support Chat Completions and Responses, since OpenAI is deprecating Chat Completions |
| 22 | What ceilings do you want per item, per batch and per month? | Set from a first measured batch. | Make it configurable per collection |
| 23 | Should a stage escalate to a stronger model when it ends Unresolved? | Not in milestone 1. | Yes; make the stronger models configurable |
| 24 | Do you want a test set of your own items with known-good results, to compare models per stage? | Yes, with dry run as the mechanism. | Default |
| 25 | How long should stage traces be kept, given that they contain private data? | Indefinitely, so any past change can be audited. | Default |

### Research sources

| # | Question | Default | Answer |
| --- | --- | --- | --- |
| 26 | Which web search backend first, and do you have keys or a SearXNG instance? | An adapter interface with Brave and SearXNG first. | Start with Exa and Kagi |
| 27 | Many driver and support pages need a real browser. Is a headless browser acceptable as a dependency? | Plain fetch in milestone 1. Decide in milestone 2. | Allow the collection owner to optionally configure  Cloudflare Browser Run |
| 28 | For sold comps: apply for eBay partner access, pay a third-party comps service, or accept asking prices and price guides labeled as such? | Asking prices and price guides, with sold data as an optional source. | Default |
| 29 | Which specialized sources matter most for your collection, so adapters are built in the right order? | Electronics, then media, then vehicles. | Default |
| 30 | May VINs or serials go to sources that require them? | Off unless granted per source. | Default |
| 31 | Should downloads be limited to the manufacturer's domain found by Identify plus approved archives? | Yes. | Default |
| 32 | What size limits apply per file and per item? A full driver set can run to gigabytes. | Caps, with a labeled link and blocker when exceeded. | Default, configurable per collection |
| 33 | Should downloaded binaries be scanned? | Type and hash checks now. A scanner hook later. | Default |
| 34 | Should outbound fetches honor robots rules, and how should Homebox identify itself? | Honor them. A generic Homebox agent string. | Default |

### Receipts

| # | Question | Default | Answer |
| --- | --- | --- | --- |
| 35 | Which file types will the mail agent upload? | `.eml`, PDF and images. | Default |
| 36 | Receipts hold addresses and payment details. May the parsing model see them, or is a local model or redaction required? | Operator-granted model only, with payment identifiers dropped from the parsed form. | Default |
| 37 | Are receipts visible to every member or owners only? | Owners, with linked originals visible on the item. | Every member |
| 38 | Is a confident receipt match applied automatically when the purchase fields are empty? | Yes when exactly one line matches model and quantity. Otherwise a question. | Default |
| 39 | Is the item price recorded with or without tax and shipping, and how are order-wide discounts allocated? | Line price after item-level discounts, tax and shipping excluded, allocation method stated. | Default |
| 40 | How should returns, refunds and cancellations be treated? | Recognized as document kinds and never used as purchase proof. | Default |

### Inbox

| # | Question | Default | Answer |
| --- | --- | --- | --- |
| 41 | Which sources belong in the Inbox at launch besides enrichment? | Enrichment, maintenance due, Garage reminders, warranties expiring and capture drafts. | Enrichment, maintenance due, Garage reminders, warranties expiring and capture drafts. |
| 42 | Is the Inbox shared across the collection or personal, and is a dismissal shared? | Shared. | Default |
| 43 | Should new questions or a finished batch send a notification through the existing notifiers? | One message per finished batch. | Default, but allow users to mark a batch as silent |
| 44 | Questions exist from milestone 1 but the Inbox ships in milestone 5. Is the interim list page acceptable, or should a minimal Inbox move earlier? | Interim list page. | Move minimal Inbox earlier |

### Operations

| # | Question | Default | Answer |
| --- | --- | --- | --- |
| 45 | How many items should run in parallel by default? | Two, bounded by provider and source rate limits. | Configurable per collection |
| 46 | Should the bundled `inventory-enrichment` MCP skill be rewritten to start built-in runs? | Yes, in milestone 1. | Default |
| 47 | Is VIN decoding wanted in Identify before the Garage stage arrives? | No. | Yes, with NHTSA API |

## 15. Left to the builder

- Table shapes for item history, batches, runs, stage attempts, transcripts and questions, on both SQLite and PostgreSQL.
- The exact output type of each stage.
- How in-process tool definitions are selected and narrowed for a stage.
- Instruction wording for each stage. The owner's process document is inspiration and is not copied.
- Page layout within the patterns the item page and AI settings already use.
- How each existing write path records into the item history.
- How an AI Researched section is recognized in a description.
- The interface of the shared receipt parsing module, and the order in which Garage capture moves onto it.
- Shipped default values for ceilings, parallelism and download caps.

### Code reference

| Area | Where |
| --- | --- |
| AI settings, grants, profiles, metering | `backend/internal/ai` |
| Lease-based job pattern | `backend/internal/ai/jobs.go` |
| In-process tool definitions | `backend/internal/mcp/tools` |
| Bundled enrichment skill | `backend/internal/mcp/skills/inventory-enrichment/SKILL.md` |
| Cited extraction and PDF reading | `backend/internal/core/garage/capture` |
| Barcode lookups and guarded image fetch | `backend/app/api/handlers/v1/v1_ctrl_product_search.go` |
| Guarded dialer | `backend/internal/sys/validate/notifier_http.go` |
| Attachment categories | `backend/internal/data/attachmentcatalog/catalog.go` |
| Recurring tasks and event bus | `backend/app/api/recurring.go` |
| Bulk action bar | `frontend/components/Item/View/table/bulk-action-bar.vue` |
| Item page shell | `frontend/components/Detail/ItemShell.vue` |
| Operator guide for AI | `docs/src/content/docs/en/quick-start/configure/ai.mdx` |
| Garage capture service | `backend/internal/core/services/service_garage_capture.go` |
| Profile operation: Chat Completions or Responses | `backend/internal/ai/adapters.go` |
| Value snapshots, the nearest thing to item history today | `backend/internal/data/ent/schema/value_snapshot.go` |
