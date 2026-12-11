/**
 * Functional requirements of the functionality "Create folder and rename" (Crear carpeta y renombrar).
 * Tests reference them through tags (@FR-01 ...); the traceability reporter reads this catalogue.
 *
 * Sources:
 *  - [UI]   Behaviour of the OpenCloud Web UI, "New > Folder" and context menu "Rename".
 *  - [CODE] web/packages/web-pkg/src/composables/resources/useIsResourceNameValid.ts
 *           (RESOURCE_NAME_MAX_BYTES = 255 in web-pkg/src/constants.ts).
 *  - [ACC]  opencloud/tests/acceptance/features/... (the project's API acceptance scenarios).
 *  - [E2E]  web/tests/e2e/features/... (the project's Gherkin UI scenarios).
 *  - assumption: true means the requirement was reconstructed from the system's behaviour
 *    (no written specification exists) and must be reported as an assumption.
 */
export interface Requirement {
  id: string
  text: string
  source: string
  assumption: boolean
}

export const requirements: Requirement[] = [
  {
    id: 'FR-01',
    text: 'An authenticated user can create a folder in the current folder of their Personal space by entering a valid name; the new folder is shown in the file list.',
    source: '[UI] New > Folder',
    assumption: true
  },
  {
    id: 'FR-02',
    text: 'The system rejects an invalid folder name, shows the corresponding message and keeps the confirm button disabled. A name is invalid when it is empty, contains "/" or "\\", equals "." or "..", starts or ends with whitespace, or is longer than 255 bytes (UTF-8).',
    source: '[CODE] useIsResourceNameValid.ts',
    assumption: true
  },
  {
    id: 'FR-03',
    text: 'The system rejects a name that is already used by another resource in the same folder, with the message "The name »<name>« is already taken".',
    source: '[CODE] useIsResourceNameValid.ts',
    assumption: true
  },
  {
    id: 'FR-04',
    text: 'An authenticated user can rename a folder from its context menu (Rename); the folder is shown with the new name and no longer with the old one.',
    source: '[UI] Context menu > Rename',
    assumption: true
  },
  {
    id: 'FR-05',
    text: 'Renaming applies the same name rules as creation (FR-02, FR-03).',
    source: '[CODE] useFileActionsRename.ts uses isFileNameValid',
    assumption: true
  },
  {
    id: 'FR-06',
    text: 'Created and renamed folders persist: they are still shown, with their last name, after reloading the page.',
    source: '[UI]',
    assumption: true
  },
  {
    id: 'FR-07',
    text: 'Cancelling the create or rename dialog leaves the file list unchanged.',
    source: '[UI] Modal "Cancel" (X)',
    assumption: true
  },
  {
    id: 'FR-08',
    text: 'A user with read-only access to a folder (e.g. a "Can view" share) cannot create or rename folders in it.',
    source: '[UI] Share roles',
    assumption: true
  },
  {
    id: 'FR-09',
    text: 'An authenticated user can share a folder in their Personal space with another existing user; the recipient appears in the shared-with list.',
    source: '[UI] Sharing sidebar',
    assumption: true
  },
  // ---------- F5: Trash bin (delete, restore, delete permanently) ----------
  {
    id: 'FR-14',
    text: 'When a resource is deleted, it disappears from its folder and appears in the trash bin.',
    source: '[ACC] coreApiTrashbin/trashbinFilesFolders.feature, [E2E] smoke/trashbinDelete.feature',
    assumption: false
  },
  {
    id: 'FR-15',
    text: 'Restoring a resource returns it to its original location with the same content (a folder, with all its content).',
    source: '[ACC] coreApiTrashbinRestore/trashbinRestore.feature',
    assumption: false
  },
  {
    id: 'FR-16',
    text: 'Deleting a resource permanently removes it from the trash bin, and it can no longer be restored.',
    source: '[ACC] coreApiTrashbin/trashbinDelete.feature',
    assumption: false
  }
]
