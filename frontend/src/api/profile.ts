import { request } from './client'
import type { OAuthProvider } from './auth'
import type { Profile, User } from './types'

export function getProfile(): Promise<Profile> {
  return request('/me/profile')
}

// Omitted fields keep their value; avatar_url '' removes the avatar.
export function updateProfile(input: { full_name?: string; avatar_url?: string }): Promise<User> {
  return request('/me', { method: 'PATCH', body: input })
}

// current_password is left out when the user has none yet (signed up with Google/GitHub).
export function changePassword(input: { current_password?: string; new_password: string }): Promise<void> {
  return request('/me/password', { method: 'PUT', body: input })
}

// Starts linking a provider; the caller navigates to the returned consent URL.
export function linkIdentity(provider: OAuthProvider): Promise<{ url: string }> {
  return request(`/me/identities/${provider}`, { method: 'POST' })
}

export function logoutAll(): Promise<void> {
  return request('/auth/logout-all', { method: 'POST' })
}
