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
| `src/fixtures.ts` | Availability check (INCONCLUSIVE), test data (names, seeding, cleanup) |
| `src/support/webdav.ts` | WebDAV helper used only for test data (seed / delete), never for verdicts |
| `src/requirements.ts` | Requirement catalogue FR-01…FR-08 |
| `tests/auth.setup.ts` | Precondition: logs in once via UI, stores the session, purges old test data |
| `tests/create-rename-folder.spec.ts` | Test cases TC-01…TC-11, scenarios SC-01, SC-02 |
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
- The setup project removes leftovers `e2e-*` from earlier interrupted runs.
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

---

# Public link (Enlace público)

Second functionality of the suite: **public link** of a file (role, password, expiration). Two actors: the owner
(the suite's logged-in user) and a **visitor without an account** (a fresh browser / request context with no session).

```bash
npx playwright test public-link            # only this functionality
npx playwright test --grep @FR-LNK-03      # one requirement
# local container instead of opencloud-compose, with Playwright's bundled Chromium:
OC_BASE_URL=https://localhost:9200 OC_USER=alan OC_PASSWORD=demo OC_BROWSER=chromium npx playwright test public-link
```

The server must run with the configuration of `opencloud-compose` (password enforced for links, policy 8/1/1/1/1,
`banned-password-list.txt`); TC-LNK-12 depends on the banned list.

| Path | Role |
|---|---|
| `src/requirements-public-link.ts` | Requirement catalogue FR-LNK-01…FR-LNK-10 (registered in `src/requirements.ts`) |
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

Common changes made for this functionality: the reporter accepts prefixed IDs (`TC-LNK-01`) and has a generic title;
`WebDav` gained `uploadFile`, `readFile`, `purgeTrash` (setup also purges `e2e-*` from the trash bin); `OC_BROWSER=chromium`.
