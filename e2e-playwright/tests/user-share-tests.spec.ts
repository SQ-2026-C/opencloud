import { test, expect } from '../src/fixtures'
import { config } from '../src/config'
import { FilesPage } from '../src/pages/FilesPage'
import { LoginPage } from '../src/pages/LoginPage'

const demoRecipient = {
    email: 'alan@example.org',
    displayName: 'Alan Turing',
    username: 'alan',
    password: 'demo'
}

test.describe('Share folder or file', () => {
    let folderName: string
    let fileName: string

    test.beforeEach(async ({ filesPage, testData, webdav }) => {
        await filesPage.open()
        folderName = testData.track(testData.name('share-folder'))
        fileName = testData.track(testData.name('share-file.txt'))

        await filesPage.createFolder(folderName)
        await webdav.createFile(fileName, 'Playwright sharing test file')
        await expect(filesPage.modal.root).toHaveCount(0)
        await filesPage.reload()
        await filesPage.expectResourceVisible(folderName)
        await filesPage.expectResourceVisible(fileName)
    })

    test('SF-01 Share a folder with user', { tag: ['@FR-06'] }, async ({ filesPage }) => {
        await filesPage.openShareDialog(folderName)
        await filesPage.shareDialog.selectRecipient(demoRecipient.email, demoRecipient.displayName)
        await filesPage.shareDialog.submitInvitation()
        await filesPage.shareDialog.expectRecipientVisible(demoRecipient.displayName)
    })

    test('SF-02 Share a file with user', { tag: ['@FR-06'] }, async ({ filesPage }) => {
        await filesPage.openShareDialog(fileName)
        await filesPage.shareDialog.selectRecipient(demoRecipient.email, demoRecipient.displayName)
        await filesPage.shareDialog.submitInvitation()
        await filesPage.shareDialog.expectRecipientVisible(demoRecipient.displayName)
    })

    test('SF-03 Share a folder containing a file with user',{ tag: ['@FR-06'] },async ({ filesPage, testData, webdav }) => {
        const nestedFileName = testData.name('inside-share-folder.txt')
        const nestedFilePath = testData.track(`${folderName}/${nestedFileName}`)
        await webdav.createFile(nestedFilePath, 'File inside the shared folder')

        await filesPage.resource(folderName).click()
        await expect(filesPage.resource(nestedFileName)).toBeVisible()
        await filesPage.open()

        await filesPage.openShareDialog(folderName)
        await filesPage.shareDialog.selectRecipient(demoRecipient.email, demoRecipient.displayName)
        await filesPage.shareDialog.submitInvitation()
        await filesPage.shareDialog.expectRecipientVisible(demoRecipient.displayName)
    })

    test('SF-04 Recipient sees shared folder in Shared with me',{ tag: ['@FR-06'] },async ({ browser, filesPage }) => {
        await filesPage.openShareDialog(folderName)
        await filesPage.shareDialog.selectRecipient(demoRecipient.email, demoRecipient.displayName)
        await filesPage.shareDialog.submitInvitation()
        await filesPage.shareDialog.expectRecipientVisible(demoRecipient.displayName)

        const recipientContext = await browser.newContext({
            baseURL: config.baseURL,
            ignoreHTTPSErrors: true,
            locale: 'en-US',
            storageState: { cookies: [], origins: [] }
        })
        try {
            const recipientPage = await recipientContext.newPage()
            const loginPage = new LoginPage(recipientPage)
            const recipientFilesPage = new FilesPage(recipientPage, demoRecipient.username)
            await loginPage.open(
                `/files/spaces/personal/${encodeURIComponent(demoRecipient.username)}`
            )
            await loginPage.login(demoRecipient.username, demoRecipient.password)
            await recipientFilesPage.waitLoaded()
            await recipientPage.goto('/files/shares/with-me')

            await expect(recipientFilesPage.resource(folderName)).toBeVisible()
        } finally {
            await recipientContext.close()
        }
    })

    test('SF-05 Recipient sees shared file in Shared with me',{ tag: ['@FR-06'] },async ({ browser, filesPage }) => {
        await filesPage.openShareDialog(fileName)
        await filesPage.shareDialog.selectRecipient(demoRecipient.email, demoRecipient.displayName)
        await filesPage.shareDialog.submitInvitation()
        await filesPage.shareDialog.expectRecipientVisible(demoRecipient.displayName)

        const recipientContext = await browser.newContext({
            baseURL: config.baseURL,
            ignoreHTTPSErrors: true,
            locale: 'en-US',
            storageState: { cookies: [], origins: [] }
        })
        try {
            const recipientPage = await recipientContext.newPage()
            const loginPage = new LoginPage(recipientPage)
            const recipientFilesPage = new FilesPage(recipientPage, demoRecipient.username)
            await loginPage.open(
                `/files/spaces/personal/${encodeURIComponent(demoRecipient.username)}`
            )
            await loginPage.login(demoRecipient.username, demoRecipient.password)
            await recipientFilesPage.waitLoaded()
            await recipientPage.goto('/files/shares/with-me')

            await expect(recipientFilesPage.resource(fileName)).toBeVisible()
        } finally {
            await recipientContext.close()
        }
    })
})

test.describe('Files by role', () => {
    test('SF-06 Read-only recipient can open and download a file but cannot edit, rename, or delete it', { tag: ['@FR-07'] }, async ({ browser, filesPage, testData, webdav }) => {
        const readOnlyFileName = testData.track(testData.name('read-only-share.txt'))
        const fileContent = 'Read-only sharing test content'

        await webdav.createFile(readOnlyFileName, fileContent)
        await filesPage.reload()
        await filesPage.expectResourceVisible(readOnlyFileName)

        await filesPage.openShareDialog(readOnlyFileName)
        await filesPage.shareDialog.selectRecipient(demoRecipient.email, demoRecipient.displayName)
        await filesPage.shareDialog.selectRole('view')
        await filesPage.shareDialog.submitInvitation()
        await filesPage.shareDialog.expectRecipientVisible(demoRecipient.displayName)

        const recipientContext = await browser.newContext({
            baseURL: config.baseURL,
            ignoreHTTPSErrors: true,
            locale: 'en-US',
            storageState: { cookies: [], origins: [] }
        })
        try {
            const recipientPage = await recipientContext.newPage()
            const loginPage = new LoginPage(recipientPage)
            const recipientFilesPage = new FilesPage(recipientPage, demoRecipient.username)
            await loginPage.open(
                `/files/spaces/personal/${encodeURIComponent(demoRecipient.username)}`
            )
            await loginPage.login(demoRecipient.username, demoRecipient.password)
            await recipientFilesPage.waitLoaded()
            await recipientPage.goto('/files/shares/with-me')
            await recipientFilesPage.expectResourceVisible(readOnlyFileName)

            await recipientFilesPage.openResource(readOnlyFileName)
            const textEditor = recipientPage.locator('.text-editor-provider .ProseMirror')
            await expect(textEditor).toContainText(fileContent)
            await expect(textEditor).toHaveAttribute('aria-readonly', 'true')

            await recipientPage.locator('#app-top-bar-close').click()
            await recipientFilesPage.expectResourceVisible(readOnlyFileName)

            const download = await recipientFilesPage.downloadResource(readOnlyFileName)
            expect(download.suggestedFilename()).toBe(readOnlyFileName)
            expect(await download.failure()).toBeNull()

            await recipientFilesPage.openContextMenu(readOnlyFileName)
            for (const actionName of ['rename', 'delete'] as const) {
                const action = recipientFilesPage.contextMenuAction(actionName)
                if (await action.isVisible()) {
                    await expect(action).toBeDisabled()
                } else {
                    await expect(action).toBeHidden()
                }
            }
        } finally {
            await recipientContext.close()
        }
    })

    test('SF-07 Recipient with edit role can edit, rename, and delete a file in a shared folder', { tag: ['@FR-07'] }, async ({ browser, filesPage, testData, webdav }) => {
        const folderName = await testData.seedFolder(testData.name('editable-share-folder'))
        const fileName = testData.name('editable-share.txt')
        const filePath = testData.track(`${folderName}/${fileName}`)
        const renamedFileName = testData.name('editable-share-renamed.txt')
        testData.track(`${folderName}/${renamedFileName}`)
        const fileContent = 'File shared with edit permission'
        const updatedContent = 'File edited by the recipient'

        await webdav.createFile(filePath, fileContent)
        await filesPage.reload()
        await filesPage.expectResourceVisible(folderName)

        await filesPage.openShareDialog(folderName)
        await filesPage.shareDialog.selectRecipient(demoRecipient.email, demoRecipient.displayName)
        await filesPage.shareDialog.selectRole('edit')
        await filesPage.shareDialog.submitInvitation()
        await filesPage.shareDialog.expectRecipientVisible(demoRecipient.displayName)

        const recipientContext = await browser.newContext({
            baseURL: config.baseURL,
            ignoreHTTPSErrors: true,
            locale: 'en-US',
            storageState: { cookies: [], origins: [] }
        })
        try {
            const recipientPage = await recipientContext.newPage()
            const loginPage = new LoginPage(recipientPage)
            const recipientFilesPage = new FilesPage(recipientPage, demoRecipient.username)
            await loginPage.open(
                `/files/spaces/personal/${encodeURIComponent(demoRecipient.username)}`
            )
            await loginPage.login(demoRecipient.username, demoRecipient.password)
            await recipientFilesPage.waitLoaded()
            await recipientPage.goto('/files/shares/with-me')
            await recipientFilesPage.expectResourceVisible(folderName)
            await recipientFilesPage.openResource(folderName)
            await recipientFilesPage.expectResourceVisible(fileName)

            await recipientFilesPage.openResource(fileName)
            const textEditor = recipientPage.locator('.text-editor-provider .ProseMirror')
            await expect(textEditor).toBeEditable()
            await expect(textEditor).toContainText(fileContent)
            await textEditor.fill(updatedContent)
            const saveButton = recipientPage.locator('#app-save-action')
            await expect(saveButton).toBeEnabled()
            await Promise.all([
                recipientPage.waitForResponse(
                    (response) =>
                        response.request().method() === 'PUT' && response.status() === 204
                ),
                saveButton.click()
            ])
            await expect(textEditor).toContainText(updatedContent)

            await recipientPage.locator('#app-top-bar-close').click()
            await recipientPage.goto('/files/shares/with-me')
            await recipientFilesPage.openResource(folderName)
            await recipientFilesPage.expectResourceVisible(fileName)
            await recipientFilesPage.renameResource(fileName, renamedFileName)

            await recipientFilesPage.openContextMenu(renamedFileName)
            const deleteAction = recipientFilesPage.contextMenuAction('delete')
            await expect(deleteAction).toBeEnabled()
            await deleteAction.click()
            await recipientFilesPage.expectResourceAbsent(renamedFileName)
        } finally {
            await recipientContext.close()
        }
    })
})


test.describe('Stop sharing file', () => {
    test('SF-08 Recipient no longer sees a file after sharing is stopped', { tag: ['@FR-08'] }, async ({ browser, filesPage, testData, webdav }) => {
        const fileName = testData.track(testData.name('stop-sharing.txt'))

        await webdav.createFile(fileName, 'File to stop sharing')
        await filesPage.reload()
        await filesPage.expectResourceVisible(fileName)

        await filesPage.openShareDialog(fileName)
        await filesPage.shareDialog.selectRecipient(demoRecipient.email, demoRecipient.displayName)
        await filesPage.shareDialog.submitInvitation()
        await filesPage.shareDialog.expectRecipientVisible(demoRecipient.displayName)
        await filesPage.shareDialog.removeRecipient(demoRecipient.displayName)

        const recipientContext = await browser.newContext({
            baseURL: config.baseURL,
            ignoreHTTPSErrors: true,
            locale: 'en-US',
            storageState: { cookies: [], origins: [] }
        })
        try {
            const recipientPage = await recipientContext.newPage()
            const loginPage = new LoginPage(recipientPage)
            const recipientFilesPage = new FilesPage(recipientPage, demoRecipient.username)
            await loginPage.open(
                `/files/spaces/personal/${encodeURIComponent(demoRecipient.username)}`
            )
            await loginPage.login(demoRecipient.username, demoRecipient.password)
            await recipientFilesPage.waitLoaded()
            await recipientPage.goto('/files/shares/with-me')

            await expect(recipientPage.getByRole('heading', { name: 'Shares (0)' })).toBeVisible()
            await recipientFilesPage.expectResourceAbsent(fileName)
        } finally {
            await recipientContext.close()
        }
    })
})