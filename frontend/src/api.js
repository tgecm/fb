async function req(path, options = {}) {
  const res = await fetch(path, {
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', ...(options.headers || {}) },
    ...options
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    const err = new Error(data.error || 'Request failed. Try again later.')
    err.missing = data.missing || null
    err.data = data
    err.status = res.status
    throw err
  }
  return data
}

export const api = {
  login: (email, password) => req('/api/login', { method: 'POST', body: JSON.stringify({ email, password }) }),
  logout: () => req('/api/logout', { method: 'POST', body: '{}' }),
  me: () => req('/api/me'),
  pages: () => req('/api/pages'),
  posts: (pageId) => req(`/api/pages/${pageId}/posts`),
  postDetail: (pageId, postId) => req(`/api/pages/${pageId}/posts/${postId}`),
  publish: (pageId, message, link) => req(`/api/pages/${pageId}/posts`, {
    method: 'POST',
    body: JSON.stringify({ message, link: link || '' })
  }),
  validateToken: (token) => req('/api/pages/validate', {
    method: 'POST',
    body: JSON.stringify({ token })
  }),
  addPage: (token) => req('/api/pages', {
    method: 'POST',
    body: JSON.stringify({ token })
  }),
  removePage: (pageId) => req(`/api/pages/${pageId}`, { method: 'DELETE' }),
  pagePermissions: (pageId) => req(`/api/pages/${pageId}/permissions`),
  recheckPermissions: (pageId) => req(`/api/pages/${pageId}/permissions/recheck`, {
    method: 'POST',
    body: '{}'
  }),
  conversations: (pageId) => req(`/api/pages/${pageId}/conversations`),
  conversationMessages: (pageId, convId) => req(`/api/pages/${pageId}/conversations/${encodeURIComponent(convId)}/messages`),
  sendMessage: (pageId, convId, message) => req(`/api/pages/${pageId}/conversations/${encodeURIComponent(convId)}/messages`, {
    method: 'POST',
    body: JSON.stringify({ message })
  }),
  getPrompts: () => req('/api/settings/prompts'),
  savePrompts: (facebook_prompt, messenger_prompt) => req('/api/settings/prompts', {
    method: 'PUT',
    body: JSON.stringify({ facebook_prompt, messenger_prompt })
  })
}

export function formatDate(iso) {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('en-GB', {
    day: '2-digit',
    month: 'short',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit'
  })
}

export function formatShortDate(iso) {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const now = Date.now()
  const diffMs = now - d.getTime()
  const mins = Math.floor(diffMs / 60000)
  if (mins >= 0 && mins < 1) return 'Just now'
  if (mins >= 1 && mins < 60) return `${mins}m ago`
  const hrs = Math.floor(mins / 60)
  if (hrs >= 1 && hrs < 24) return `${hrs}h ago`
  const days = Math.floor(hrs / 24)
  if (days >= 1 && days < 7) return `${days}d ago`
  return d.toLocaleDateString('en-GB', { day: '2-digit', month: 'short' })
}

export function formatNumber(n) {
  if (n == null || Number.isNaN(Number(n))) return '0'
  return Number(n).toLocaleString('en-US')
}

export function getInitials(name) {
  if (!name) return '?'
  const parts = String(name).trim().split(/\s+/).filter(Boolean)
  if (parts.length === 0) return '?'
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase()
  return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase()
}
