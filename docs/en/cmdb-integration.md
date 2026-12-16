# CMDB and inventory sources

## The short version

TideMargin does not ship a BlueKing adapter or a ServiceNow adapter. It ships a **declarative mapping engine**: tell it where the list lives, how pages are fetched, which field is the stable ID and which one carries capacity, and the object becomes a capacity resource.

The reason is simple: CMDBs share no interface. BlueKing has two generations with different paths and auth, NetBox is REST with tokens, ServiceNow uses the Table API, and Device42, iTop and GLPI each page and name fields differently. Hard-coding any one vendor into the core guarantees the next question is "why only that one?".

So only three things are fixed here: **the data contract, the identity rule, and the reconciliation flow**. Vendor differences stay in configuration.

## Data contract

An upstream object needs two fields at minimum: a stable ID and a name. Everything else can be absent.

| Meaning | Required | When missing |
|---|---|---|
| Stable ID | yes | Objects without an ID are ignored |
| Name | no | Falls back to the stable ID |
| Capacity total | no | Empty means "ownership only", no quota |
| Allocated | no | Display only, never used as utilisation |
| Unit | no | Defaults to `vCPU` |
| Ownership: group / project / env / module | no | Left empty, never guessed |
| Owner | no | Marked "unassigned" |
| Tags | no | Array or comma-separated string, merged with system tags |

**Allocated is not used.** `cpu_allocated` in a CMDB means "handed out", not "running". Water level, peak and headroom still come from metrics only. This boundary is not negotiable, otherwise capacity review becomes a comfortable lie.

## Identity: externalId is the only key

Every imported object gets `externalId = <connection ID>:<type>:<upstream ID>`, for example `cmdb-prod:host:1001`. It has three properties:

1. **Stable.** Renaming, regrouping or resizing upstream never changes it.
2. **Reconcilable.** The next discovery matches on it and updates in place instead of inserting a duplicate.
3. **Non-destructive.** If the derived local ID is already owned by a manually created resource with a different `externalId`, the import is rejected with an explanation instead of overwriting it.

There are only four outcomes:

| Case | Rule | Action |
|---|---|---|
| New | `externalId` unknown, local ID free | Create the resource |
| Update | `externalId` already present | Refresh name, ownership, owner, total, allocated; keep local thresholds, window and metric binding |
| Unchanged | `externalId` matches and fields are identical | Skip with "already up to date" |
| Conflict | Local ID taken by a different `externalId` | Skip and explain; never overwrite |

![Reconciliation states in the discovery drawer](/screenshots/cmdb-reconcile.png)

Green "will update" means the row is refreshed in place; red "ID conflict" means an upstream object collided with a manually created resource, and a human has to decide who owns that ID.

## Sync and stale marking

Reconciled import writes "the rows you selected"; sync aligns "everything upstream". Both share the same `externalId` rules and differ only in scope and in what happens to objects that disappear.

- **Manual sync**: the **Sync** button on a source card calls `POST /api/connections/{id}/sync`, reads every upstream object and writes it to the catalog.
- **Scheduled sync**: set an interval under **Settings → Tasks & reports → Inventory sync** (minutes; 0 disables it, 5–1440). The scheduler checks once a minute and syncs every enabled inventory connection when due; each run lands in the task center as "Scheduled inventory sync".

Sync adds two states on top of the four reconciliation outcomes:

| Case | Rule | Action |
|---|---|---|
| Stale | Carries `origin:<connection>` and its `externalId` starts with `<connection>:`, but is absent from this upstream response | Append the `stale` tag; never delete. The catalog shows "offline" |
| Revived | A `stale` object shows up upstream again | Update in place and remove the `stale` tag |

![Catalog after reconciliation and sync](/screenshots/cmdb-sync.png)

Boundaries:

- A row whose `externalId` was edited by hand no longer starts with `<connection>:` and is never marked stale.
- Manually created resources have no `origin:` tag and are never touched by sync.
- `stale` is an ordinary tag: searchable, ignored by water-level math, and it neither disables nor deletes the evidence chain. Retiring the resource stays a human decision.

## CSV fallback import

Systems with no API that can only export a spreadsheet can use **CSV import** at the top right of **Sources**: upload a UTF-8 or GBK `.csv`, or paste text into the drawer (limits: 5 MB / 5000 rows).

- **Automatic mapping**: comma, tab and semicolon delimiters and BOM-prefixed Excel exports are detected; column headers are matched in Chinese and English (asset ID, hostname, domain, type, total, allocated, business group, project, env, owner, tags, and so on) and every mapping can be adjusted in the drawer. Only one column is mandatory — a stable ID; unmapped fields fall back to defaults (`vm` / `host` / `vCPU` / "unassigned").
- **Same reconciliation as sync**: the source identity is derived from the file name (or the source name you enter) as `csv-<slug>`, and each row is keyed by `externalId = <source>:csv:<stable ID>`. Re-importing the same source creates new rows, updates renamed ones, marks absent ones `stale`, and revives them when they return. Manual resources and ID conflicts are never overwritten.
- **Preview before write**: the drawer shows new / will-update / no-quota / will-be-stale counts plus skipped row numbers and reasons (missing ID, duplicate ID, non-numeric capacity) before you commit.
- **Format notes**: capacity accepts thousands separators (`"1,024"`); tags may be separated by comma, semicolon, pipe or the Chinese enumeration comma; an empty capacity is treated as 0 (ownership only, excluded from water-level math).
- **Full-list semantics**: every import is treated as the complete inventory for that source. The export must contain every object you want to keep, or previously imported rows missing from it are marked offline.

![Importing inventory from CSV: auto-mapping, reconciliation preview and skipped rows](/screenshots/csv-import.png)

## After import: batch metric binding

Inventory import answers "where does the resource come from, who owns it and what is the quota". Water levels still come from a metrics source. **Batch bind metrics** at the top right of the Resources page renders one query template across many resources:

- Only enabled connections that advertise the `metrics` capability are listed; pick window and step (default `30d` / `1h`).
- Placeholders: `{{name}}`, `{{id}}`, `{{nativeId}}` (the upstream ID after the last colon of externalId, e.g. the CSV asset ID), `{{externalId}}`, `{{group}}`, `{{project}}`, `{{env}}`, `{{module}}`, `{{owner}}`. At least one placeholder is required; static queries are rejected so a batch cannot silently point at one series.
- Scopes: unbound, imported-and-unbound, or all resources; narrow with search and tick individual rows. The drawer previews the first five rendered queries.
- Writes touch only `sourceId / query / window / step`; quota, allocation, ownership and `externalId` are preserved, so a later inventory sync cannot drop the binding. Each row still goes through resource validation; failures are skipped with a reason.

![Batch metric binding: rendering a query template with placeholders](/screenshots/batch-bind.png)

## Connecting a source

1. Open **Sources → Connector catalog** and pick **Generic inventory / CMDB**.
2. Enter the list endpoint. Fixed query parameters can stay in the URL for GET.
3. Configure auth: the token field holds an **environment variable name**, injected at process start. The header and scheme are configurable (`Authorization: Bearer`, `X-API-Key`, and so on).
4. Set the list path and the object ID path. These two are mandatory; the rest can be filled in later.
5. Use **Test connection** to verify URL, credentials and list path, then save.
6. Open **Discover resources**, review new/update/conflict counts, and write the selection.

### Configuration reference

| Field | Meaning | Default |
|---|---|---|
| Endpoint | Read-only JSON endpoint | required |
| Method | `GET` or `POST` for search-style APIs | `GET` |
| Token env var | Only the variable name is stored | empty |
| Auth header / scheme | Sent as `<scheme> <token>`; empty scheme sends the token alone | `Authorization` / `Bearer` |
| List path | Dotted path to the array, e.g. `data.items` | required |
| Object ID path | Upstream stable key | required |
| Name path | Display name | `name` |
| Total / allocated paths | Numbers or numeric strings | empty |
| Unit | Static unit | `vCPU` |
| Domain / type | Normalised domain and type | `vm` / `host` |
| Ownership paths | Group, project, env, module, owner, tags | empty |
| Pagination | `offset`, `page` or `none` | `offset` |
| Page size | Objects per page, max 2000 | `200` |
| POST body template | Supports `{{offset}}`, `{{limit}}`, `{{page}}` | `{}` |

The form uses `offset`, `limit` and `page`. If an upstream insists on `start` or `pageSize`, rewrite it at the gateway, or override `offsetParam` / `limitParam` / `pageParam` through the API config. That is cheaper than adding ten toggles to the core.

### Two mapping examples

**Flat response with offset paging**

```json
{
  "data": {
    "items": [
      {"id": 1001, "name": "vm-order-01", "cpu_total": 32, "cpu_allocated": 21,
       "biz": {"name": "Trading platform"}, "owner": "Chen", "tags": ["prod"]}
    ],
    "total": 1
  }
}
```

Config: `itemsPath=data.items`, `idPath=id`, `totalPath=cpu_total`, `allocatedPath=cpu_allocated`, `groupPath=biz.name`, `ownerPath=owner`, `tagsPath=tags`, `pagination=offset`.

**POST search-style API**

```json
{"start": 0, "limit": 200}
```

Config: `method=POST`, `body={"start": {{offset}}, "limit": {{limit}}}`, `pagination=offset` (the placeholders advance with the page), and the list path as returned.

BlueKing and NetBox can be described with the same fields, but the docs do not call them "officially supported": paths, auth and paging vary by version. Tune the mapping against the real response instead of copying a config. That is the difference between a reference and a commitment.

## Operating rules

CMDB integration is a chain with an owner, not a one-off click. Five rules worth writing down:

1. **Every mapping has an owner.** Name the person who maintains field mappings and explains the numbers; record which system and which table the data comes from.
2. **Rehearse before production.** Run discovery against a test database first and check new/conflict counts before writing production.
3. **Conflicts are human decisions.** The system never overwrites manual resources. Resolve by changing the local ID, or by confirming the manual row is obsolete and deleting it. Do not "fix" a conflict by editing `externalId`.
4. **Rename is an update.** Re-run discovery after an upstream rename. History and reviews stay attached to the same row; deleting and recreating loses the evidence chain.
5. **Retire with stale, not delete.** Nothing is deleted automatically. Objects that disappear upstream get the `stale` tag from sync and stay in the catalog until a human retires or removes them.

## Explicit non-goals

- **No vendor plugin marketplace.** Signing, deep nesting or non-JSON protocols wait until a second real request appears.
- **No write-back.** No tickets, no CMDB edits, no autoscaling.
- **No automatic deletion.** Disappearing upstream is not the same as being decommissioned.

## Known limits

- One discovery reads at most 20 pages of up to 2000 objects; add a server-side filter beyond that.
- JSON only. XML/SOAP needs a JSON bridge.
- Nested arrays (one host with many disks) are not expanded into multiple resources; a path pointing at an array yields an empty field.