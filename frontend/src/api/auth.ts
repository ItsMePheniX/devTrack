import { apiBase, request } from './client'
import type { AuthResponse, LoginInput, MeResponse, RegisterInput } from './types'

export function register(input: RegisterInput): Promise<AuthResponse> {
  return request('/auth/register', { method: 'POST', body: input })
}

export function login(input: LoginInput): Promise<AuthResponse> {
  return request('/auth/login', { method: 'POST', body: input })
}

export function me(): Promise<MeResponse> {
  return request('/me')
}

// Ends this session on the server (the refresh cookie is cleared and the
// current access token stops working). Always succeeds from the caller's
// point of view: logging out locally must not depend on the network.
export async function logout(): Promise<void> {
  try {
    await request('/auth/logout', { method: 'POST' })
  } catch {
    // Offline or already logged out: nothing more to do.
  }
}

export type OAuthProvider = 'google' | 'github'

// The sign-in providers the server has configured (empty when none are).
export function oauthProviders(): Promise<{ providers: OAuthProvider[] }> {
  return request('/auth/providers')
}

// Full-page URL that starts the provider sign-in; the server sends the
// browser back to /auth/callback?next=... when it is done.
export function oauthStartURL(provider: OAuthProvider, next: string): string {
  return `${apiBase()}/auth/oauth/${provider}/start?next=${encodeURIComponent(next)}`
}

// Trades the refresh cookie for an access token. Used after OAuth sign-in,
// where the server can only set the cookie (the browser was redirected).
export function refreshSession(): Promise<AuthResponse> {
  return request('/auth/refresh', { method: 'POST' })
}
