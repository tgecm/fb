import { useEffect, useState } from 'react'
import { api, formatDate } from './api.js'

const REQUIRED_PERMISSIONS = [
  'pages_show_list',
  'pages_read_engagement',
  'pages_manage_posts',
  'pages_messaging',
  'pages_manage_metadata',
  'business_management',
  'public_profile'
]

const PROMPT_MAX = 8000

function Stat({ label, value }) {
  return (
    <div className="stat">
      <div className="stat-value">{value}</div>
      <div className="stat-label">{label}</div>
    </div>
  )
}

function PermBadge({ granted }) {
  return granted
    ? <span className="badge-granted">Granted</span>
    : <span className="badge-missing">Missing</span>
}

function PermissionTable({ permissions }) {
  const grantedSet = new Set(
    (permissions || []).filter((p) => p.granted).map((p) => p.permission || p.name)
  )
  return (
    <table className="perm-table">
      <thead>
        <tr><th>Permission</th><th>Status</th></tr>
      </thead>
      <tbody>
        {REQUIRED_PERMISSIONS.map((name) => (
          <tr key={name}>
            <td><code>{name}</code></td>
            <td><PermBadge granted={grantedSet.has(name)} /></td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function Login({ onDone }) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e) {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      const data = await api.login(email, password)
      onDone(data.email)
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="center">
      <div className="card login-card">
        <h1>Facebook Page Dashboard</h1>
        <p className="muted">Sign in to manage your Facebook Page.</p>
        <form onSubmit={submit}>
          <label>Email</label>
          <input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoComplete="username" placeholder="admin@example.com" />
          <label>Password</label>
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" placeholder="Password" />
          {error && <div className="error">{error}</div>}
          <button className="btn primary full" type="submit" disabled={busy}>{busy ? 'Signing in...' : 'Sign in'}</button>
        </form>
      </div>
    </div>
  )
}

function AddPageForm({ onSaved, onClose }) {
  const [token, setToken] = useState('')
  const [showToken, setShowToken] = useState(false)
  const [result, setResult] = useState(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [saving, setSaving] = useState(false)

  async function validate() {
    setError('')
    setResult(null)
    setBusy(true)
    try {
      const data = await api.validateToken(token.trim())
      setResult(data)
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  async function save() {
    setError('')
    setSaving(true)
    try {
      await api.addPage(token.trim())
      setToken('')
      setResult(null)
      onSaved()
    } catch (err) {
      setError(err.missing && err.missing.length
        ? `${err.message} Missing: ${err.missing.join(', ')}.`
        : err.message)
    } finally {
      setSaving(false)
    }
  }

  const missing = result
    ? (result.missing || REQUIRED_PERMISSIONS.filter((name) =>
        !(result.permissions || []).some((p) => (p.permission || p.name) === name && p.granted)))
    : []

  return (
    <div className="card">
      <div className="row-between">
        <h3>Add New Page</h3>
        <button className="btn small" onClick={onClose}>Close</button>
      </div>
      <label>Page access token</label>
      <div className="token-row">
        <input
          type={showToken ? 'text' : 'password'}
          value={token}
          onChange={(e) => setToken(e.target.value)}
          placeholder="Paste your Page access token"
          autoComplete="off"
        />
        <button className="btn" type="button" onClick={() => setShowToken((v) => !v)}>
          {showToken ? 'Hide' : 'Show'}
        </button>
      </div>
      <p className="muted small">
        Paste a never-expiring Page access token from your Meta app. It is checked first and stored
        encrypted on the server — only the last 4 characters are ever shown.
      </p>
      {error && <div className="error">{error}</div>}
      <button className="btn primary" disabled={!token.trim() || busy} onClick={validate}>
        {busy ? 'Checking...' : 'Validate token'}
      </button>
      {result && (
        <div className="confirm">
          <p>
            Found Page: <strong>{result.page?.name || result.name || 'Unknown Page'}</strong>
            {result.page?.id && <span className="muted small"> (ID: {result.page.id})</span>}
          </p>
          <PermissionTable permissions={result.permissions} />
          {missing.length > 0 ? (
            <div className="error">
              Cannot save this Page yet. Missing required permissions: {missing.join(', ')}.
              Grant them in your Meta app and try again.
            </div>
          ) : (
            <p className="muted small">All required permissions are granted.</p>
          )}
          <button
            className="btn primary"
            disabled={!result.can_save || saving}
            onClick={save}
          >
            {saving ? 'Saving...' : 'Save Page'}
          </button>
        </div>
      )}
    </div>
  )
}

function Pages({ onSelect }) {
  const [pages, setPages] = useState(null)
  const [error, setError] = useState('')
  const [showAdd, setShowAdd] = useState(false)
  const [removing, setRemoving] = useState(null)
  const [confirmRemove, setConfirmRemove] = useState(null)

  function load() {
    setError('')
    api.pages().then((d) => setPages(d.pages)).catch((e) => setError(e.message))
  }

  useEffect(load, [])

  async function removePage(p) {
    setRemoving(p.id)
    setError('')
    try {
      await api.removePage(p.id)
      setConfirmRemove(null)
      load()
    } catch (e) {
      setError(e.message)
    } finally {
      setRemoving(null)
    }
  }

  return (
    <div>
      <div className="row-between">
        <div>
          <h2>Pages you manage</h2>
          <p className="muted">Select a Page to view its posts and publish new posts.</p>
        </div>
        <button className="btn primary" onClick={() => setShowAdd((v) => !v)}>
          {showAdd ? 'Cancel' : 'Add New Page'}
        </button>
      </div>
      {showAdd && (
        <AddPageForm
          onSaved={() => { setShowAdd(false); load() }}
          onClose={() => setShowAdd(false)}
        />
      )}
      {error && <div className="error">{error}</div>}
      {!pages && !error && <div className="muted">Loading Pages...</div>}
      {pages && pages.length === 0 && <div className="card">No Pages connected yet.</div>}
      {pages && pages.map((p) => (
        <div className="card page-card" key={p.id}>
          {p.picture_url && <img className="page-pic" src={p.picture_url} alt="" />}
          <div className="grow">
            <div className="page-name">{p.name}</div>
            <div className="muted">{p.category || 'Facebook Page'}{p.followers ? ` - ${p.followers.toLocaleString()} followers` : ''}</div>
            <div className="muted small">Page ID: {p.id}</div>
            {p.token_last4 && <div className="muted small">Token: ...{p.token_last4}</div>}
            {p.last_checked_at && <div className="muted small">Last checked: {formatDate(p.last_checked_at)}</div>}
          </div>
          <div className="row">
            <button className="btn primary" onClick={() => onSelect(p)}>View posts</button>
            {confirmRemove === p.id ? (
              <>
                <button className="btn" disabled={removing === p.id} onClick={() => removePage(p)}>
                  {removing === p.id ? 'Removing...' : 'Confirm remove'}
                </button>
                <button className="btn" onClick={() => setConfirmRemove(null)}>Cancel</button>
              </>
            ) : (
              <button className="btn" onClick={() => setConfirmRemove(p.id)}>Remove</button>
            )}
          </div>
        </div>
      ))}
    </div>
  )
}

function PermissionsView({ onGoToPages }) {
  const [pages, setPages] = useState(null)
  const [perms, setPerms] = useState({})
  const [error, setError] = useState('')
  const [busyId, setBusyId] = useState(null)

  useEffect(() => {
    api.pages()
      .then((d) => {
        setPages(d.pages)
        return Promise.all((d.pages || []).map((p) =>
          api.pagePermissions(p.id)
            .then((r) => ({ id: p.id, data: r }))
            .catch((e) => ({ id: p.id, error: e.message }))
        ))
      })
      .then((results) => {
        const map = {}
        results.forEach((r) => { map[r.id] = r })
        setPerms(map)
      })
      .catch((e) => setError(e.message))
  }, [])

  async function recheck(pageId) {
    setBusyId(pageId)
    setError('')
    try {
      const data = await api.recheckPermissions(pageId)
      setPerms((prev) => ({ ...prev, [pageId]: { id: pageId, data } }))
    } catch (e) {
      setError(e.message)
    } finally {
      setBusyId(null)
    }
  }

  return (
    <div>
      <h2>Permissions</h2>
      <p className="muted">Required Facebook permissions for each connected Page.</p>
      {error && <div className="error">{error}</div>}
      {!pages && !error && <div className="muted">Loading...</div>}
      {pages && pages.length === 0 && (
        <div className="card">
          <p>No Pages connected yet. Add a Page first.</p>
          <button className="btn primary" onClick={onGoToPages}>Add a Page</button>
        </div>
      )}
      {pages && pages.map((p) => {
        const entry = perms[p.id]
        const list = entry?.data?.permissions || entry?.data || []
        const lastChecked = entry?.data?.last_checked_at || p.last_checked_at
        return (
          <div className="card" key={p.id}>
            <div className="row-between">
              <div>
                <div className="page-name">{p.name}</div>
                <div className="muted small">Page ID: {p.id}</div>
              </div>
              <button className="btn" disabled={busyId === p.id} onClick={() => recheck(p.id)}>
                {busyId === p.id ? 'Checking...' : 'Re-check'}
              </button>
            </div>
            {entry?.error && <div className="error">{entry.error}</div>}
            {!entry && <div className="muted">Loading permissions...</div>}
            {entry && !entry.error && <PermissionTable permissions={Array.isArray(list) ? list : []} />}
            {lastChecked && <div className="muted small">Last checked: {formatDate(lastChecked)}</div>}
          </div>
        )
      })}
    </div>
  )
}

function MessengerView() {
  const [pages, setPages] = useState(null)
  const [pageId, setPageId] = useState('')
  const [convs, setConvs] = useState(null)
  const [selected, setSelected] = useState(null)
  const [messages, setMessages] = useState(null)
  const [error, setError] = useState('')
  const [msgError, setMsgError] = useState('')
  const [loading, setLoading] = useState(false)
  const [loadingMsgs, setLoadingMsgs] = useState(false)
  const [reply, setReply] = useState('')
  const [sending, setSending] = useState(false)

  useEffect(() => {
    api.pages()
      .then((d) => {
        setPages(d.pages)
        if (d.pages && d.pages.length > 0) setPageId(d.pages[0].id)
      })
      .catch((e) => setError(e.message))
  }, [])

  function loadConvs(id) {
    if (!id) return
    setLoading(true)
    setError('')
    setSelected(null)
    setMessages(null)
    setMsgError('')
    api.conversations(id)
      .then((d) => setConvs(d.conversations || []))
      .catch((e) => setError(e.message))
      .finally(() => setLoading(false))
  }

  useEffect(() => { if (pageId) loadConvs(pageId) }, [pageId])

  function openConv(conv) {
    setSelected(conv)
    setMessages(null)
    setMsgError('')
    setReply('')
    setLoadingMsgs(true)
    api.conversationMessages(pageId, conv.conversation_id || conv.id)
      .then((d) => setMessages(d.messages || []))
      // A single conversation failing must NOT wipe the list: the
      // error is shown only in the chat pane.
      .catch((e) => setMsgError(e.message))
      .finally(() => setLoadingMsgs(false))
  }

  async function sendReply() {
    if (!selected || !reply.trim() || sending) return
    setSending(true)
    setMsgError('')
    try {
      const data = await api.sendMessage(pageId, selected.conversation_id || selected.id, reply.trim())
      if (data.message) setMessages((prev) => [...(prev || []), data.message])
      setReply('')
    } catch (e) {
      setMsgError(e.message)
    } finally {
      setSending(false)
    }
  }

  return (
    <div>
      <div className="row-between">
        <div>
          <h2>Messenger</h2>
          <p className="muted">Read and reply to conversations from your Page.</p>
        </div>
        <button className="btn" disabled={!pageId || loading} onClick={() => loadConvs(pageId)}>Refresh</button>
      </div>
      {error && <div className="error">{error}</div>}
      {pages && pages.length > 1 && (
        <div>
          <label>Page</label>
          <select value={pageId} onChange={(e) => setPageId(e.target.value)}>
            {pages.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </div>
      )}
      {pages && pages.length === 0 && <div className="card">No Pages connected yet.</div>}
      {loading && <div className="muted">Loading conversations...</div>}
      {!loading && convs && (
        <div className="chat-layout">
          <div className="conv-list">
            {convs.length === 0 && <div className="muted">No conversations yet.</div>}
            {convs.map((c) => (
              <div
                key={c.conversation_id || c.id}
                className={'conv-item' + (selected && (selected.conversation_id || selected.id) === (c.conversation_id || c.id) ? ' active' : '')}
                onClick={() => openConv(c)}
              >
                <div className="conv-name">{c.participant_name || c.participant || 'Unknown'}</div>
                <div className="muted small">
                  {c.updated_time ? formatDate(c.updated_time) : ''}
                  {c.message_count != null ? ` - ${c.message_count} messages` : ''}
                </div>
              </div>
            ))}
          </div>
          <div className="chat-view">
            {!selected && <div className="muted">Select a conversation to view messages.</div>}
            {selected && loadingMsgs && <div className="muted">Loading messages...</div>}
            {msgError && <div className="error">{msgError}</div>}
            {selected && !loadingMsgs && messages && messages.length === 0 && !msgError && (
              <div className="muted">No messages in this conversation yet.</div>
            )}
            {selected && !loadingMsgs && messages && messages.map((m, i) => {
              const outgoing = m.direction === 'out' || m.direction === 'outgoing' || m.is_outgoing || m.from_page
              return (
                <div key={m.message_id || m.id || i} className={outgoing ? 'msg-out' : 'msg-in'}>
                  <div className="msg-sender">{m.sender_name || (outgoing ? 'Page' : 'Customer')}</div>
                  <div className="msg-text">{m.text || m.message || ''}</div>
                  {m.created_time && <div className="muted small">{formatDate(m.created_time)}</div>}
                </div>
              )
            })}
            {selected && (
              <div className="reply-box">
                <textarea
                  rows="2"
                  value={reply}
                  onChange={(e) => setReply(e.target.value)}
                  onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); sendReply() } }}
                  maxLength={2000}
                  placeholder="Write a reply..."
                />
                <button className="btn primary" disabled={!reply.trim() || sending} onClick={sendReply}>
                  {sending ? 'Sending...' : 'Send'}
                </button>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

function PromptsView() {
  const [facebookPrompt, setFacebookPrompt] = useState('')
  const [messengerPrompt, setMessengerPrompt] = useState('')
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    api.getPrompts()
      .then((d) => {
        setFacebookPrompt(d.facebook_prompt || '')
        setMessengerPrompt(d.messenger_prompt || '')
      })
      .catch((e) => setError(e.message))
      .finally(() => setLoading(false))
  }, [])

  async function save() {
    setError('')
    setSuccess('')
    setBusy(true)
    try {
      await api.savePrompts(facebookPrompt, messengerPrompt)
      setSuccess('Prompts saved.')
    } catch (e) {
      setError(e.message)
    } finally {
      setBusy(false)
    }
  }

  if (loading) return <div className="muted">Loading prompts...</div>

  return (
    <div>
      <h2>AI Prompts</h2>
      <p className="muted">System prompts for the AI agents. Saved on the server.</p>
      {error && <div className="error">{error}</div>}
      {success && <div className="success">{success}</div>}
      <div className="card">
        <h3>Facebook AI Agent Prompt</h3>
        <p className="muted small">
          Used for Facebook Page AI work. Sent to the AI before the customer&apos;s message.
          Placeholders: {'{{page_name}}'}, {'{{shop_name}}'}.
        </p>
        <textarea
          rows="10"
          value={facebookPrompt}
          onChange={(e) => setFacebookPrompt(e.target.value)}
          maxLength={PROMPT_MAX}
          placeholder="Write the Facebook AI agent prompt..."
        />
        <div className="muted small right">{facebookPrompt.length} / {PROMPT_MAX}</div>
      </div>
      <div className="card">
        <h3>Messenger AI Agent Prompt</h3>
        <p className="muted small">
          Used for Messenger replies. Sent to the AI before the customer&apos;s message.
          Placeholders: {'{{page_name}}'}, {'{{shop_name}}'}.
        </p>
        <textarea
          rows="10"
          value={messengerPrompt}
          onChange={(e) => setMessengerPrompt(e.target.value)}
          maxLength={PROMPT_MAX}
          placeholder="Write the Messenger AI agent prompt..."
        />
        <div className="muted small right">{messengerPrompt.length} / {PROMPT_MAX}</div>
      </div>
      <button className="btn primary" disabled={busy} onClick={save}>
        {busy ? 'Saving...' : 'Save prompts'}
      </button>
    </div>
  )
}

function Posts({ page, onBack, onOpen, refreshKey }) {
  const [posts, setPosts] = useState(null)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const [loading, setLoading] = useState(true)

  function load() {
    setLoading(true)
    setError('')
    setNote('')
    api.posts(page.id)
      .then((d) => { setPosts(d.posts); if (d.note) setNote(d.note) })
      .catch((e) => setError(e.message))
      .finally(() => setLoading(false))
  }

  useEffect(load, [page.id, refreshKey])

  return (
    <div>
      <button className="btn link" onClick={onBack}>&larr; All Pages</button>
      <div className="row-between">
        <div>
          <h2>{page.name}</h2>
          <p className="muted">Posts published by this Page, with engagement.</p>
        </div>
        <button className="btn" onClick={load} disabled={loading}>Refresh</button>
      </div>
      {error && <div className="error">{error}</div>}
      {note && <div className="muted small">{note}</div>}
      {loading && <div className="muted">Loading posts...</div>}
      {!loading && posts && posts.length === 0 && (
        <div className="card">No posts yet. Publish your first post from the form below.</div>
      )}
      {!loading && posts && posts.map((p) => (
        <div className="card post-card" key={p.id} onClick={() => onOpen(p)}>
          {p.picture_url && <img className="post-thumb" src={p.picture_url} alt="" />}
          <div className="grow">
            <div className="muted small">{formatDate(p.created_time)}</div>
            <div className="post-message">{p.message || '(No text)'}</div>
            <div className="stats">
              <span>{p.likes} likes</span>
              <span>{p.comments} comments</span>
              <span>{p.shares} shares</span>
            </div>
          </div>
          {p.permalink_url && (
            <a className="btn small" href={p.permalink_url} target="_blank" rel="noreferrer" onClick={(e) => e.stopPropagation()}>View on Facebook</a>
          )}
        </div>
      ))}
      <CreatePost page={page} onPublished={load} />
    </div>
  )
}

function CreatePost({ page, onPublished }) {
  const [message, setMessage] = useState('')
  const [link, setLink] = useState('')
  const [confirming, setConfirming] = useState(false)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [busy, setBusy] = useState(false)

  async function publish() {
    setError('')
    setBusy(true)
    try {
      const data = await api.publish(page.id, message, link)
      setSuccess(`Published. Post ID: ${data.post.id}`)
      setMessage('')
      setLink('')
      setConfirming(false)
      onPublished()
    } catch (err) {
      setError(err.message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="card">
      <h3>Create post</h3>
      <p className="muted">This publishes a post to {page.name}. Only publish when the Page owner asks for it.</p>
      <label>Message</label>
      <textarea rows="4" value={message} onChange={(e) => setMessage(e.target.value)} maxLength={2000} placeholder="Write your post..." />
      <div className="muted small right">{message.length} / 2000</div>
      <label>Link (optional)</label>
      <input type="url" value={link} onChange={(e) => setLink(e.target.value)} placeholder="https://example.com/page" />
      {error && <div className="error">{error}</div>}
      {success && <div className="success">{success}</div>}
      {!confirming ? (
        <button className="btn primary" disabled={!message.trim()} onClick={() => setConfirming(true)}>Review and publish</button>
      ) : (
        <div className="confirm">
          <p>Publish this post to <strong>{page.name}</strong> now?</p>
          <div className="preview">{message}</div>
          {link && <div className="muted small">{link}</div>}
          <div className="row">
            <button className="btn primary" disabled={busy} onClick={publish}>{busy ? 'Publishing...' : 'Yes, publish now'}</button>
            <button className="btn" disabled={busy} onClick={() => setConfirming(false)}>Cancel</button>
          </div>
        </div>
      )}
    </div>
  )
}

function PostDetail({ page, post, onBack }) {
  const [detail, setDetail] = useState(null)
  const [error, setError] = useState('')

  useEffect(() => {
    api.postDetail(page.id, post.id)
      .then((d) => setDetail(d))
      .catch((e) => setError(e.message))
  }, [page.id, post.id])

  const p = detail ? detail.post : post

  return (
    <div>
      <button className="btn link" onClick={onBack}>&larr; Back to posts</button>
      <div className="card">
        <div className="muted small">{formatDate(p.created_time)}</div>
        <p className="detail-message">{p.message || '(No text)'}</p>
        {p.picture_url && <img className="detail-img" src={p.picture_url} alt="" />}
        <div className="stats-row">
          <Stat label="Likes" value={p.likes} />
          <Stat label="Comments" value={p.comments} />
          <Stat label="Shares" value={p.shares} />
          <Stat label="Reactions" value={p.reactions} />
        </div>
        {p.permalink_url && <a className="btn small" href={p.permalink_url} target="_blank" rel="noreferrer">View on Facebook</a>}
      </div>
      {error && <div className="error">{error}</div>}
      {detail && (
        <div className="card">
          <h3>Recent comments</h3>
          {detail.comments.length === 0 && <p className="muted">No comments yet.</p>}
          {detail.comments.map((c, i) => (
            <div className="comment" key={i}>
              <div className="comment-name">{c.name}</div>
              <div>{c.message}</div>
              <div className="muted small">{formatDate(c.created_time)}</div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

const NAV_ITEMS = [
  { id: 'pages', label: 'Pages' },
  { id: 'permissions', label: 'Permissions' },
  { id: 'messenger', label: 'Messenger' },
  { id: 'prompts', label: 'AI Prompts' }
]

export default function App() {
  const [user, setUser] = useState(null)
  const [checking, setChecking] = useState(true)
  const [view, setView] = useState('pages')
  const [page, setPage] = useState(null)
  const [post, setPost] = useState(null)
  const [refreshKey, setRefreshKey] = useState(0)

  useEffect(() => {
    api.me().then((d) => setUser(d.email)).catch(() => setUser(null)).finally(() => setChecking(false))
  }, [])

  async function logout() {
    await api.logout().catch(() => {})
    setUser(null)
    setPage(null)
    setPost(null)
    setView('pages')
  }

  function goToView(v) {
    setView(v)
    setPage(null)
    setPost(null)
  }

  if (checking) return <div className="center muted">Loading...</div>
  if (!user) return <Login onDone={setUser} />

  return (
    <div className="app">
      <header className="topbar">
        <div className="brand">Facebook Page Dashboard</div>
        <div className="top-right">
          <span className="muted small">{user}</span>
          <button className="btn small" onClick={logout}>Sign out</button>
        </div>
      </header>
      <div className="layout">
        <nav className="nav">
          {NAV_ITEMS.map((item) => (
            <button
              key={item.id}
              className={'nav-item' + (view === item.id && !page ? ' active' : '')}
              onClick={() => goToView(item.id)}
            >
              {item.label}
            </button>
          ))}
        </nav>
        <main className="main">
          {view === 'pages' && !page && <Pages onSelect={(p) => { setPage(p); setPost(null) }} />}
          {view === 'pages' && page && !post && (
            <Posts page={page} refreshKey={refreshKey} onBack={() => setPage(null)} onOpen={setPost} />
          )}
          {view === 'pages' && page && post && (
            <PostDetail page={page} post={post} onBack={() => { setPost(null); setRefreshKey((k) => k + 1) }} />
          )}
          {view === 'permissions' && <PermissionsView onGoToPages={() => goToView('pages')} />}
          {view === 'messenger' && <MessengerView />}
          {view === 'prompts' && <PromptsView />}
        </main>
      </div>
      <footer className="footer muted small">Posts are published only when the Page owner asks in this Dashboard.</footer>
    </div>
  )
}
