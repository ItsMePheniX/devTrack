// Only same-site paths, never back to the auth pages (open-redirect guard).
export function safeRedirect(target?: string): string {
  if (!target || !target.startsWith('/') || target.startsWith('//') || /[\\\s]/.test(target)) return '/'
  if (target.startsWith('/login') || target.startsWith('/register') || target.startsWith('/auth/')) return '/'
  return target
}
