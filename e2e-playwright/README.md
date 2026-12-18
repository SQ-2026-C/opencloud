# E2E — Crear carpeta y renombrar (OpenCloud)

Functional system-level tests (black box, through the UI) for the functionality
**Create folder and rename** of OpenCloud Web. Playwright + TypeScript, Page Object pattern.

## Run

Prerequisites: the system deployed (`cd ../opencloud-compose && docker compose up -d`), Node 18+, Google Chrome.

```bash
npm install
npm test                         # whole suite (headless)
npm run test:headed              # watch it in the browser
npx playwright test --grep @FR-05   # only tests that verify FR-05
npm run report                   # HTML report with traces/screenshots of failures
```

Configuration (env vars, defaults in `src/config.ts`): `OC_BASE_URL`
(`https://cloud.opencloud.localtest.me:4443`), `OC_USER` (`admin`), `OC_PASSWORD` (`admin`, = `INITIAL_ADMIN_PASSWORD` in `opencloud-compose/.env`).

Outputs in `results/`: `traceability.md` / `.json` (requirement → test cases → verdicts),
`junit.xml`, `html/` report, `artifacts/` (trace + screenshot of each failed test).

## Fill isolated storage for fault-tolerance testing

The PowerShell uploader is in `../tests/fault-tolerance-test/fill-storage.ps1`. Run it from the
repository root after starting the isolated stack. It sends sequential WebDAV `PUT` requests using
Basic Auth and leaves successful uploads in place.

```powershell
$env:OC_BASE_URL = "http://localhost:19200"
& ".\tests\fault-tolerance-test\fill-storage.ps1"
```

Defaults are 4 MiB per file and at most 128 uploads. Override them with
`FAULT_TEST_UPLOAD_SIZE_BYTES` and `FAULT_TEST_MAX_UPLOADS`. The script only allows the isolated
target at `localhost:19200`; it refuses other hosts or ports. The username defaults to `admin`;
the password defaults to `admin` (or `FAULT_TEST_ADMIN_PASSWORD` if set). Set `OC_USER` and
`OC_PASSWORD` to override them. Use the same admin password configured when the isolated stack
was first initialized.

Each successful PUT is read back and checked against the uploaded bytes. This matters because
the storage service can reject a write with HTTP 507 even when the WebDAV request reports success;
the uploader stops if the file is missing or differs.

## Probe the full-storage HTTP response with Playwright

This probe uses Playwright's API client against the isolated WebDAV frontend. Unlike
the regular E2E suite, it does not run the authentication setup or purge existing `e2e-*` data.
It measures the time until the upload response and checks that HTTP 507 arrives in under 200 ms.
It also downloads each listed existing file, checking the HTTP status and completeness of every
response; the result reports the successful downloads as a fraction and percentage.
If the attempted upload unexpectedly succeeds, it checks that file and removes it only when the
stored bytes match.

Run it from the repository root:

```powershell
cd .\opencloud\e2e-playwright
$env:OC_BASE_URL = "http://localhost:19200"
$env:FAULT_TEST_DOWNLOAD_FILES = "e2e-<run-id>-fault-fill-001.bin;e2e-<run-id>-fault-fill-010.bin;e2e-<run-id>-fault-fill-062.bin"
$env:FAULT_TEST_DOWNLOAD_EXPECTED_BYTES = "4194304"
node .\scripts\probe-storage-full.mjs
```

Node and the Playwright package are needed on the host running the script, not inside OpenCloud.
The target is restricted to `localhost:19200`. The default upload size is 4 MiB; override it with
`FAULT_TEST_UPLOAD_SIZE_BYTES`. `FAULT_TEST_DOWNLOAD_FILES` is a semicolon-separated list of
existing filenames in the user's root (for example files created by `fill-storage.ps1`);
`FAULT_TEST_DOWNLOAD_EXPECTED_BYTES` is optional and applies to each listed file. Credentials use
`OC_USER` and `OC_PASSWORD`, with `FAULT_TEST_ADMIN_PASSWORD` as a password fallback.

## Structure

| Path | Role |
|---|---|
| `src/pages/LoginPage.ts` | Page Object: sign-in page |
| `src/pages/FilesPage.ts` | Page Object: Files app (New › Folder, context menu › Rename, assertions) |
| `src/pages/ResourceNameModal.ts` | Page Object (component): the create/rename dialog |
| `src/pages/TrashbinPage.ts` | Page Object: trash bin of the Personal space (restore, delete permanently) |
| `src/fixtures.ts` | Availability check (INCONCLUSIVE), test data (names, seeding, cleanup) |
| `src/support/webdav.ts` | WebDAV helper used only for test data (seed / delete), never for verdicts |
| `src/requirements.ts` | Requirement catalogue FR-01…FR-21, numbered and worded as in the delivery document (team-C-p3, section 3.2) |
| `tests/auth.setup.ts` | Precondition: logs in once via UI, stores the session, purges old test data |
| `../tests/fault-tolerance-test/fill-storage.ps1` | Opt-in sequential WebDAV uploader for the isolated fault-tolerance stack |
| `tests/create-rename-folder.spec.ts` | Test cases CR-01…CR-05 (as in the delivery document), TC-07…TC-10, scenarios SC-01, SC-02 |
| `tests/user-share-tests.spec.ts` | F3 Share with users: test cases SF-01…SF-08 |
| `tests/trashbin.spec.ts` | F5 Trash bin: test cases TR-01…TR-05 |
| `tests/chained-scenarios.spec.ts` | Scenarios that chain functionalities: SC-03 (F2 → F5), SC-04 (F3 → F5) |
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

The catalogue (`src/requirements.ts`) has all the requirements of the delivery document, FR-01…FR-21, with the same
numbering, wording and source. A requirement without tests is reported as UNVERIFIED in the traceability matrix.
Create folder and rename verifies:

| ID | Requirement | Source |
|---|---|---|
| FR-04 | The user can create a folder or rename a resource with a valid name; the resource is shown with that name and keeps its content. | [E2E] `file-action/rename.feature` |
| FR-05 | The system rejects, with a message and without creating or renaming anything, a name that is empty; contains `/` or `\`; is `.` or `..`; starts or ends with whitespace; exceeds 255 bytes; or already exists in the folder. | [SUP] `useIsResourceNameValid.ts` |

Persistence after reloading the page is checked as part of FR-04 ("the resource is shown").

## Test cases

| ID | Requirements | Technique | Input | Expected result |
|---|---|---|---|---|
| CR-01 | FR-04 | EP (valid class), main course | `e2e-<run>-Informe final 2026` | Dialog closes, folder in list, still there after reload |
| CR-02a–g | FR-05 | EP (one test per invalid class) | `""`, `a/b`, `a\b`, `.`, `..`, ` x`, `x ` | Matching message, Create disabled, `aria-invalid=true` |
| CR-03a | FR-04, FR-05 | BVA max | 255 bytes ASCII | Folder created |
| CR-03b | FR-05 | BVA max+1 | 256 bytes ASCII | "The name is too long", Create disabled |
| CR-03c | FR-05 | BVA (bytes ≠ chars) | `ñ` × 128 = 256 bytes / 128 chars | "The name is too long" |
| CR-03d | FR-04, FR-05 | BVA min | 1 character | Folder created |
| CR-04 | FR-05 | EP (duplicate) | name of an existing folder | "The name »x« is already taken", Create disabled |
| CR-05 | FR-04, FR-05 | State transition: invalid → valid → created | `x ` then `x` | Error, then no error + Create enabled, then folder created |
| TC-07 | FR-04 | EP (valid), main course | `e2e-<run>-renamed ñandú` | New name shown, old absent, also after reload |
| TC-08a,b,e,g | FR-05 | EP (invalid classes, rename) | `""`, `a/b`, `..`, `x ` | Matching message, confirm disabled |
| TC-08h | FR-05 | BVA max+1 (rename) | 256 bytes | "The name is too long" |
| TC-09 | FR-05 | EP (duplicate, rename) | name of a sibling folder | "already taken", confirm disabled |
| TC-10 | FR-05 | Exception course | re-enter the current name | Not reported as "already taken" |
| SC-01 | FR-04 | Scenario | login → create → rename → reload | Renamed folder persists; original absent |
| SC-02 | FR-04, FR-05 | Scenario | create A, B → rename B→A (rejected) → rename B→C → reload | A and C exist, B absent |

State model of the dialog used by CR-05: `Closed → Open(valid) ⇄ Open(invalid)`;
`Open(valid) --confirm--> Closed + resource created/renamed`;
`Open(invalid) --confirm-->` not possible (button disabled).

## F5 — Trash bin (delete, restore, delete permanently)

Run only this functionality: `npx playwright test tests/trashbin.spec.ts` (or `--grep "@FR-19|@FR-20|@FR-21"`).

| ID | Requirement | Source |
|---|---|---|
| FR-19 | When a resource is deleted, it disappears from its folder and appears in the trash bin. | [ACC] `coreApiTrashbin/trashbinFilesFolders.feature`, [E2E] `smoke/trashbinDelete.feature` |
| FR-20 | Restoring a resource returns it to its original location with the same content (a folder, with all its content). | [ACC] `coreApiTrashbinRestore/trashbinRestore.feature` |
| FR-21 | Deleting a resource permanently removes it from the trash bin, and it can no longer be restored. | [ACC] `coreApiTrashbin/trashbinDelete.feature` |

State model: `Active --delete--> InTrash --restore--> Active`; `InTrash --delete permanently--> Purged` (final).

| ID | Requirements | Technique | Input | Expected result |
|---|---|---|---|---|
| TR-01 | FR-19 | State transition Active → InTrash | Delete a file (context menu) | `"x" was moved to trash bin`; absent from the list (also after reload); shown in the trash bin |
| TR-02 | FR-20 | State transition InTrash → Active | Restore a file deleted from a subfolder | `x was restored successfully`; absent from the trash bin; back in its original folder; downloaded content identical |
| TR-03 | FR-19, FR-20 | EP (folder with content) | Delete a folder with 1 subfolder and 1 file, then restore it | One trash entry (children not listed); restored with its subfolder and file |
| TR-04 | FR-21 | State transition InTrash → Purged | Delete permanently, confirm | Dialog `Permanently delete file »x«`; absent from the trash bin (also after reload) and from Files |
| TR-05 | FR-21 | Invalid transition Purged → restore | Look for the purged file | Not offered in the trash bin (no item, no context menu) and not back in Files |

Preconditions (the resources to delete) are seeded with WebDAV; deleting, restoring, deleting permanently and all verdicts go through the UI.

## Chained scenarios

Run only these: `npx playwright test tests/chained-scenarios.spec.ts`.

| ID | Functionalities | Requirements | Steps | Expected result |
|---|---|---|---|---|
| SC-03 | F2 → F5 | FR-04, FR-19, FR-20 | Create a folder (UI) with a file inside → rename it → open it → delete it → restore it → reload | The renamed folder keeps its file after renaming; one trash entry; restored with its last name and its file (downloaded content identical) |
| SC-04 | F3 → F5 (owner, recipient) | FR-06, FR-07, FR-19, FR-20 | Owner shares a folder with a file, role *Can edit* → recipient sees it in *Shared with me* and deletes the file → owner restores it from the trash bin | The file is not in the recipient's trash bin but in the owner's (as `folder/file`); after the restore the recipient sees it again |

SC-04 uses the demo user `alan` (`DEMO_USERS=true` in `opencloud-compose/.env`). Where the deleted file of a shared
folder goes is not stated by FR-19; the oracle is the project's scenario "delete and restore a file inside a received
shared folder" ([E2E] `smoke/trashbinDelete.feature`).

---

# Public link (Enlace público)

Second functionality of the suite: **public link** of a file (role, password, expiration). Two actors: the owner
(the suite's logged-in user) and a **visitor without an account** (a fresh browser / request context with no session).

```bash
npx playwright test public-link            # only this functionality
npx playwright test --grep @FR-11         # one requirement
```

The server must run with the configuration of `opencloud-compose` (password enforced for links, policy 8/1/1/1/1,
`banned-password-list.txt`); TC-LNK-12 depends on the banned list.

| Path | Role |
|---|---|
| `src/pages/SharingPanel.ts` | Page Object: Share panel (Add link, list of public links) |
| `src/pages/CreateLinkModal.ts` | Page Object (component): "Copy link for »x«" dialog: role, password + policy rules, confirm |
| `src/pages/PublicLinkPage.ts` | Page Object: what the visitor sees at `/s/<token>` (password prompt, errors, content) |
| `src/pages/DeletedFilesPage.ts` | Page Object: Deleted files (restore), for scenario SC-LNK-02 |
| `src/support/publicLinks.ts` | `PublicLinksApi` (owner, OCS sharing API) and `Visitor` (public WebDAV, no session) |
| `src/fixtures-public-link.ts` | Fixtures: seeded file (+ trash purge), links API, visitor (HTTP and browser) |
| `tests/public-link.spec.ts` | TC-LNK-01…20, SC-LNK-01, SC-LNK-02 |

**Interfaces.** UI for the main course, the policy indicator and the two scenarios; the HTTP boundary for the breadth
(policy at the server, decision table of access, lifecycle). The link URL is read back from the API because a headless
browser cannot read the clipboard. Verdicts are taken from what the owner or the visitor observes.

**Techniques.** EP + BVA of the password (P1–P7 classes, 7/8 and 72/73 characters); decision table
password-at-creation × role × password-at-access × operation (R1–R7); state transitions of the link
(Inexistent → Active → Expired / Deleted / Resource in trash bin). Full design: `p3/f3-enlace-publico-casos.md` (team folder).

**Known failing tests (findings, not test errors):**

| Test | Finding |
|---|---|
| TC-LNK-11j | 73-character password → `500 "grpc create public share request failed"` instead of a 4xx with the reason |
| TC-LNK-16 | Expiration in the past → the same uninformative 500 |
| TC-LNK-20 | Reported expiration has seconds in place of minutes (`10:20:30` → `10:30:30`): `reva/v3/pkg/conversions/main.go:418` formats with `"2006-01-02 15:05:05"` |
| SC-LNK-02 (annotation) | Requirements gap: after restoring a deleted file, its old link works again with the same password |

Common changes made for this functionality: F4 requirements FR-09…FR-18 in `src/requirements.ts`; the reporter
accepts prefixed IDs (`TC-LNK-01`); `WebDav` gained `uploadFile` and `readFile` (`purgeTrash` is shared with F5).
