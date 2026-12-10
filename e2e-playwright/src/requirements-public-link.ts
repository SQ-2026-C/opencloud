import type { Requirement } from './requirements'

/**
 * Functional requirements of the functionality "Public link" (Enlace público): role, password, expiration.
 * IDs are prefixed (FR-LNK-xx) so they do not collide with the other functionalities of the suite.
 *
 * Sources:
 *  - [E2E] web/tests/e2e/features/shares/link.feature
 *  - [ACC] opencloud/tests/acceptance/features/apiSharingNg*
 *  - [CFG] opencloud-compose/docker-compose.yml: OC_SHARING_PUBLIC_SHARE_MUST_HAVE_PASSWORD=true,
 *          OC_PASSWORD_POLICY_* (8 / 1 / 1 / 1 / 1), config/opencloud/banned-password-list.txt
 *  - [OBS] observed on the deployed system (OpenCloud 9.2.0)
 * There is no written specification: every requirement is an assumption.
 */
export const publicLinkRequirements: Requirement[] = [
  {
    id: 'FR-LNK-01',
    text: 'The owner can create a public link for a file from Share › Add link; it is listed under "Public links" with its role. Roles offered for a file: "Can view" (view, download) and "Can edit" (view, upload, edit, download, delete).',
    source: '[E2E] link.feature, [OBS]',
    assumption: true
  },
  {
    id: 'FR-LNK-02',
    text: 'Every public link requires a password: a link cannot be created without one. The dialog proposes a generated password that satisfies the password policy.',
    source: '[CFG] OC_SHARING_PUBLIC_SHARE_MUST_HAVE_PASSWORD=true, [OBS]',
    assumption: true
  },
  {
    id: 'FR-LNK-03',
    text: 'The link password must have 8 to 72 characters and at least 1 uppercase letter, 1 lowercase letter, 1 digit and 1 special character. The UI shows which rules are met and keeps "Copy link" disabled while any rule fails.',
    source: '[CFG] OC_PASSWORD_POLICY_*, [OBS] (72-character maximum shown by the UI)',
    assumption: true
  },
  {
    id: 'FR-LNK-04',
    text: 'A password of the banned-password list (e.g. "OpenCloud-1") is rejected even if it satisfies the rules.',
    source: '[CFG] banned-password-list.txt',
    assumption: true
  },
  {
    id: 'FR-LNK-05',
    text: 'A visitor without an account gets access only with the correct password: without a password they cannot continue; with a wrong one they see "Incorrect password" and get no access.',
    source: '[E2E] link.feature, [OBS]',
    assumption: true
  },
  {
    id: 'FR-LNK-06',
    text: 'With "Can view" the visitor can read and download but not modify the file; with "Can edit" the visitor can modify its content.',
    source: '[ACC] apiSharingNg*, [OBS]',
    assumption: true
  },
  {
    id: 'FR-LNK-07',
    text: 'An expiration date in the past is not accepted. A link gives access until it expires and none afterwards. The system reports the expiration that was set.',
    source: '[E2E] link.feature, [OBS]',
    assumption: true
  },
  {
    id: 'FR-LNK-08',
    text: 'A deleted public link no longer gives access.',
    source: '[E2E] link.feature',
    assumption: true
  },
  {
    id: 'FR-LNK-09',
    text: 'While the linked file is in the trash bin, the link gives no access ("The resource could not be located, it may not exist anymore.").',
    source: '[OBS]',
    assumption: true
  },
  {
    id: 'FR-LNK-10',
    text: 'When the system rejects the creation of a link, it answers with a client error (4xx) that states the reason.',
    source: 'Assumption: consistency with the other rejections of the same API (400 + reason)',
    assumption: true
  }
]
