import { randomBytes } from 'node:crypto'
import { request } from '@playwright/test'

const baseURL = process.env.OC_BASE_URL ?? 'http://localhost:19200'
const target = new URL(baseURL)

if (!['localhost', '127.0.0.1', '[::1]'].includes(target.hostname) || target.port !== '19200') {
  throw new Error('Refusing to upload: OC_BASE_URL must target the isolated stack at localhost:19200')
}

const user = process.env.OC_USER ?? 'admin'
const password = process.env.OC_PASSWORD ?? process.env.FAULT_TEST_ADMIN_PASSWORD ?? 'admin'
const sizeText = process.env.FAULT_TEST_UPLOAD_SIZE_BYTES ?? String(4 * 1024 * 1024)
const size = Number(sizeText)
const downloadFilesText = process.env.FAULT_TEST_DOWNLOAD_FILES ?? process.env.FAULT_TEST_DOWNLOAD_FILE
const downloadFilenames = downloadFilesText?.split(';').map((filename) => filename.trim()).filter(Boolean) ?? []
const expectedDownloadSizeText = process.env.FAULT_TEST_DOWNLOAD_EXPECTED_BYTES
const expectedDownloadSize = expectedDownloadSizeText === undefined ? undefined : Number(expectedDownloadSizeText)

if (!Number.isSafeInteger(size) || size <= 0) {
  throw new Error('FAULT_TEST_UPLOAD_SIZE_BYTES must be a positive safe integer')
}
if (downloadFilenames.length === 0 || downloadFilenames.some((filename) => filename === '.' || filename === '..' || /[\\/]/.test(filename))) {
  throw new Error("FAULT_TEST_DOWNLOAD_FILES must contain one or more existing filenames separated by ';'")
}
if (expectedDownloadSize !== undefined && (!Number.isSafeInteger(expectedDownloadSize) || expectedDownloadSize <= 0)) {
  throw new Error('FAULT_TEST_DOWNLOAD_EXPECTED_BYTES must be a positive safe integer')
}

const filename = `e2e-playwright-full-${Date.now()}.bin`
const uploadURL = new URL(
  `remote.php/dav/files/${encodeURIComponent(user)}/${encodeURIComponent(filename)}`,
  `${baseURL.replace(/\/+$/, '')}/`
)
const authorization = `Basic ${Buffer.from(`${user}:${password}`, 'utf8').toString('base64')}`
const payload = randomBytes(size)
const context = await request.newContext({ timeout: 60_000 })

try {
  const putStarted = performance.now()
  const response = await context.put(uploadURL.toString(), {
    data: payload,
    headers: {
      authorization,
      'content-type': 'application/octet-stream'
    }
  })
  const rejectionTimeMs = performance.now() - putStarted
  const responseBody = await response.text()
  const failures = []

  console.log(`PUT ${filename}: HTTP ${response.status()} ${response.statusText()} in ${rejectionTimeMs.toFixed(2)} ms`)
  console.log(`Uploaded ${size} bytes; request id: ${response.headers()['x-request-id'] ?? '(not provided)'}`)
  if (responseBody) console.log(`Response body: ${responseBody}`)

  if (response.status() !== 507) {
    failures.push(`Expected upload HTTP 507; received HTTP ${response.status()}.`)
  } else if (rejectionTimeMs >= 200) {
    failures.push(`Upload was rejected in ${rejectionTimeMs.toFixed(2)} ms; expected less than 200 ms.`)
  } else {
    console.log(`PASS: upload rejected with HTTP 507 in less than 200 ms (${rejectionTimeMs.toFixed(2)} ms).`)
  }

  if ([200, 201, 204].includes(response.status())) {
    let readBackStatus = 'not checked'
    const readBack = await context.get(uploadURL.toString(), { headers: { authorization } })
    readBackStatus = String(readBack.status())

    if (readBack.status() === 200) {
      const storedPayload = await readBack.body()
      if (storedPayload.equals(payload)) {
        await context.delete(uploadURL.toString(), { headers: { authorization } })
        console.log('Removed the test file after verifying it was fully stored.')
      } else {
        console.error('Test file was stored with content that differs from the upload; left it for inspection.')
      }
    }
    failures.push(`Read-back status for the attempted upload was ${readBackStatus}.`)
  }

  let successfulDownloads = 0
  for (const downloadFilename of downloadFilenames) {
    const downloadURL = new URL(
      `remote.php/dav/files/${encodeURIComponent(user)}/${encodeURIComponent(downloadFilename)}`,
      `${baseURL.replace(/\/+$/, '')}/`
    )
    const downloadStarted = performance.now()

    try {
      const download = await context.get(downloadURL.toString(), { headers: { authorization } })
      const downloadedPayload = await download.body()
      const downloadTimeMs = performance.now() - downloadStarted
      const contentLength = Number(download.headers()['content-length'])
      console.log(`GET ${downloadFilename}: HTTP ${download.status()} (${downloadedPayload.length} bytes) in ${downloadTimeMs.toFixed(2)} ms`)

      if (download.status() !== 200) {
        failures.push(`Expected download HTTP 200 for ${downloadFilename}; received HTTP ${download.status()}.`)
      } else if (downloadedPayload.length === 0) {
        failures.push(`Download ${downloadFilename} returned an empty body.`)
      } else if (Number.isFinite(contentLength) && contentLength !== downloadedPayload.length) {
        failures.push(`Download ${downloadFilename} was incomplete: expected ${contentLength} bytes, received ${downloadedPayload.length}.`)
      } else if (expectedDownloadSize !== undefined && downloadedPayload.length !== expectedDownloadSize) {
        failures.push(`Download ${downloadFilename} had ${downloadedPayload.length} bytes; expected ${expectedDownloadSize}.`)
      } else {
        successfulDownloads++
      }
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error)
      failures.push(`Download ${downloadFilename} failed: ${message}`)
    }
  }

  const downloadPercentage = (successfulDownloads / downloadFilenames.length) * 100
  console.log(`Downloads successful: ${successfulDownloads}/${downloadFilenames.length} (${downloadPercentage.toFixed(1)}%).`)
  if (successfulDownloads === downloadFilenames.length) {
    console.log('PASS: all selected files downloaded completely while storage was full.')
  }

  if (failures.length > 0) {
    throw new Error(failures.join(' '))
  }
} finally {
  await context.dispose()
}
