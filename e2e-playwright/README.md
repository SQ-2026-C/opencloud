# E2E — Crear carpeta y renombrar (OpenCloud)

Functional system-level tests (black box, through the UI) for the functionality
**Create folder and rename** of OpenCloud Web. Playwright + TypeScript, Page Object pattern.

## Run

Prerequisites: the system deployed (`cd ../opencloud-compose && docker compose up -d`), Node 18+, Google Chrome.

```bash
npm install
npm test                         # whole suite (headless)
npm run test:headed              # watch it in the browser
npx playwright test --grep @FR-02   # only tests that verify FR-02
npm run report                   # HTML report with traces/screenshots of failures
```

Configuration (env vars, defaults in `src/config.ts`): `OC_BASE_URL`
(`https://cloud.opencloud.localtest.me:4443`), `OC_USER` (`admin`), `OC_PASSWORD` (`admin`, = `INITIAL_ADMIN_PASSWORD` in `opencloud-compose/.env`).

Outputs in `results/`: `traceability.md` / `.json` (requirement → test cases → verdicts),
`junit.xml`, `html/` report, `artifacts/` (trace + screenshot of each failed test).

## Structure

| Path | Role |
|---|---|
| `src/pages/LoginPage.ts` | Page Object: sign-in page |
| `src/pages/FilesPage.ts` | Page Object: Files app (New › Folder, context menu › Rename, assertions) |
| `src/pages/ResourceNameModal.ts` | Page Object (component): the create/rename dialog |
| `src/pages/TrashbinPage.ts` | Page Object: trash bin of the Personal space (restore, delete permanently) |
| `src/fixtures.ts` | Availability check (INCONCLUSIVE), test data (names, seeding, cleanup) |
| `src/support/webdav.ts` | WebDAV helper used only for test data (seed / delete), never for verdicts |
| `src/requirements.ts` | Requirement catalogue FR-01…FR-08 |
| `tests/auth.setup.ts` | Precondition: logs in once via UI, stores the session, purges old test data |
| `tests/create-rename-folder.spec.ts` | Test cases TC-01…TC-11, scenarios SC-01, SC-02 |
| `tests/trashbin.spec.ts` | F5 Trash bin: test cases TR-01…TR-05 |
| `reporters/traceability-reporter.ts` | Builds the traceability matrix from the `@FR-xx` tags |

## Recorded flow → stable locators

The recorded XPaths contain ids generated on each page load or derived from the resource's UUID;
they are replaced by attributes that the components always render.

| Step | Recorded XPath | Locator used |
|---|---|---|
| Login | (not recorded) | `#oc-login-username`, `#oc-login-password`, `button[type=submit]` |
| "+ New" | `//*[@id="app-floating-action-button-…-files-floating-action-button"]` | same id (stable) |
| "Folder" | `//*[@id="new-folder-btn"]` | same id (stable) |
| Folder name | `//*[@id="create-folder-input"]` | same id (stable) |
| Create | `//*[@id="oc-modal-actions-e995a3ab-…"]/button` (UUID per modal) | `.oc-modal .oc-modal-body-actions-confirm` |
| "⋮" of the folder | `//*[@id="context-menu-trigger-0da4…129a"]` (resource UUID) | `[data-test-context-menu-resource-name="<name>"]` |
| Rename | `//*[@id="oc-files-context-actions-tertiary"]/li[2]/button` (position) | `#oc-files-context-actions-tertiary .oc-files-actions-rename-trigger` |
| New name | `//*[@id="oc-textinput-12"]` (counter) | `.oc-modal input[type=text]` |
| Confirm | `//*[@id="web"]/div[2]/div/div[3]/div/button` (position) | `.oc-modal .oc-modal-body-actions-confirm` |

Waits are on observable conditions only (Playwright auto-waiting + `expect(...).toBeVisible/toBeDisabled/toHaveCount(0)`,
`waitForURL`); there is no fixed `waitForTimeout`.

## Test data control

- Every resource the suite creates is named `e2e-<runId>-<label>` (`runId` = timestamp of the run), so runs never collide.
- Each test registers the names it creates; the `testData` fixture deletes them (WebDAV `DELETE`) after the test, pass or fail.
- Rename tests get their starting folder from WebDAV `MKCOL` (precondition independent of the create UI).
- The setup project removes leftovers `e2e-*` from earlier interrupted runs, also from the trash bin (WebDAV `trash-bin` endpoint).
- Tests run serially (1 worker) on one account, so the state of the Personal space is deterministic.

## Inconclusive verdict

Before any test, `config.json` of the server is requested. If the system is not reachable, every test is skipped with
reason `INCONCLUSIVE: system not available (...)` and reported as **INCONCLUSIVE** in the matrix (not FAIL).
If a test fails and the system is no longer reachable afterwards, it is also reported INCONCLUSIVE.
Check: `OC_BASE_URL=https://localhost:65000 npm test`.

## Requirements

All are reconstructed from the system's behaviour / its source code (no written specification): **assumptions**.

| ID | Requirement | Source |
|---|---|---|
| FR-01 | An authenticated user can create a folder in the current folder of their Personal space by entering a valid name; it is shown in the list. | UI |
| FR-02 | An invalid name is rejected with its message and the confirm button stays disabled: empty; contains `/` or `\`; equals `.` or `..`; leading/trailing whitespace; > 255 bytes (UTF-8). | `web-pkg/.../useIsResourceNameValid.ts`, `RESOURCE_NAME_MAX_BYTES = 255` |
| FR-03 | A name already used by another resource in the same folder is rejected: "The name »x« is already taken". | same |
| FR-04 | A folder can be renamed from its context menu; it is shown with the new name, not the old one. | UI |
| FR-05 | Rename applies the same name rules (FR-02, FR-03). | `useFileActionsRename.ts` |
| FR-06 | Created/renamed folders persist after reloading the page. | UI |
| FR-07 | Cancelling the create or rename dialog leaves the list unchanged. | UI |
| FR-08 | A user with read-only access cannot create or rename folders there. | UI (share roles) — **not automated** |

## Test cases

| ID | Requirements | Technique | Input | Expected result |
|---|---|---|---|---|
| TC-01 | FR-01, FR-06 | EP (valid class), main course | `e2e-<run>-Informe final 2026` | Dialog closes, folder in list, still there after reload |
| TC-02a–g | FR-02 | EP (one test per invalid class) | `""`, `a/b`, `a\b`, `.`, `..`, ` x`, `x ` | Matching message, Create disabled, `aria-invalid=true` |
| TC-03a | FR-01, FR-02 | BVA max | 255 bytes ASCII | Folder created |
| TC-03b | FR-02 | BVA max+1 | 256 bytes ASCII | "The name is too long", Create disabled |
| TC-03c | FR-02 | BVA (bytes ≠ chars) | `ñ` × 128 = 256 bytes / 128 chars | "The name is too long" |
| TC-03d | FR-01, FR-02 | BVA min | 1 character | Folder created |
| TC-04 | FR-03 | EP (duplicate) | name of an existing folder | "The name »x« is already taken", Create disabled |
| TC-05 | FR-02, FR-01 | State transition: invalid → valid → created | `x ` then `x` | Error, then no error + Create enabled, then folder created |
| TC-06 | FR-07 | State transition: open → cancelled | valid name, Cancel | No folder (also after reload) |
| TC-07 | FR-04, FR-06 | EP (valid), main course | `e2e-<run>-renamed ñandú` | New name shown, old absent, also after reload |
| TC-08a,b,e,g | FR-05, FR-02 | EP (invalid classes, rename) | `""`, `a/b`, `..`, `x ` | Matching message, confirm disabled |
| TC-08h | FR-05, FR-02 | BVA max+1 (rename) | 256 bytes | "The name is too long" |
| TC-09 | FR-05, FR-03 | EP (duplicate, rename) | name of a sibling folder | "already taken", confirm disabled |
| TC-10 | FR-05, FR-03 | Exception course | re-enter the current name | Not reported as "already taken" |
| TC-11 | FR-07 | State transition: open → cancelled (rename) | new name, Cancel | Original name kept |
| SC-01 | FR-01, FR-04, FR-06 | Scenario | login → create → rename → reload | Renamed folder persists; original absent |
| SC-02 | FR-01, FR-03, FR-04, FR-05, FR-06 | Scenario | create A, B → rename B→A (rejected) → rename B→C → reload | A and C exist, B absent |

State model of the dialog used by TC-05/06/11: `Closed → Open(valid) ⇄ Open(invalid)`;
`Open(valid) --confirm--> Closed + resource created/renamed`; `Open(*) --cancel--> Closed, list unchanged`;
`Open(invalid) --confirm-->` not possible (button disabled).

## F5 — Trash bin (delete, restore, delete permanently)

Run only this functionality: `npx playwright test tests/trashbin.spec.ts` (or `--grep "@FR-1[456]"`).

| ID | Requirement | Source |
|---|---|---|
| FR-14 | When a resource is deleted, it disappears from its folder and appears in the trash bin. | [ACC] `coreApiTrashbin/trashbinFilesFolders.feature`, [E2E] `smoke/trashbinDelete.feature` |
| FR-15 | Restoring a resource returns it to its original location with the same content (a folder, with all its content). | [ACC] `coreApiTrashbinRestore/trashbinRestore.feature` |
| FR-16 | Deleting a resource permanently removes it from the trash bin, and it can no longer be restored. | [ACC] `coreApiTrashbin/trashbinDelete.feature` |

State model: `Active --delete--> InTrash --restore--> Active`; `InTrash --delete permanently--> Purged` (final).

| ID | Requirements | Technique | Input | Expected result |
|---|---|---|---|---|
| TR-01 | FR-14 | State transition Active → InTrash | Delete a file (context menu) | `"x" was moved to trash bin`; absent from the list (also after reload); shown in the trash bin |
| TR-02 | FR-15 | State transition InTrash → Active | Restore a file deleted from a subfolder | `x was restored successfully`; absent from the trash bin; back in its original folder; downloaded content identical |
| TR-03 | FR-14, FR-15 | EP (folder with content) | Delete a folder with 1 subfolder and 1 file, then restore it | One trash entry (children not listed); restored with its subfolder and file |
| TR-04 | FR-16 | State transition InTrash → Purged | Delete permanently, confirm | Dialog `Permanently delete file »x«`; absent from the trash bin (also after reload) and from Files |
| TR-05 | FR-16 | Invalid transition Purged → restore | Look for the purged file | Not offered in the trash bin (no item, no context menu) and not back in Files |

Preconditions (the resources to delete) are seeded with WebDAV; deleting, restoring, deleting permanently and all verdicts go through the UI.

