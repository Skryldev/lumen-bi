// Test-account credentials for the browser scripts. They come from the
// environment only; a working password is never committed (ADR-0005).
export function requireCredentials() {
  const email = process.env.E2E_EMAIL ?? ''
  const password = process.env.E2E_PASSWORD ?? ''
  if (email === '' || password === '') {
    console.error('E2E_EMAIL and E2E_PASSWORD are required (an existing admin account).')
    process.exit(2)
  }
  return { email, password }
}
