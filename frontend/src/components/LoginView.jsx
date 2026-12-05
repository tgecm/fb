import { useState } from 'react'
import { ArrowRight, Eye, EyeOff, Lock, ShieldCheck } from 'lucide-react'
import { api } from '../api.js'
import { BrandMark, InlineNotice } from './ui.jsx'

export function LoginView({ onDone }) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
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
    <div className="min-h-screen grid lg:grid-cols-12 items-stretch bg-white dark:bg-[#0B0F17]">
      {/* Left: Focused Sign-In Column */}
      <div className="lg:col-span-6 xl:col-span-5 flex flex-col justify-between px-6 py-8 sm:px-12 lg:px-16">
        <div className="flex items-center gap-2.5">
          <BrandMark size={30} />
          <span className="font-display text-lg font-bold tracking-tight text-slate-900 dark:text-white whitespace-nowrap">
            Facebook Page Dashboard
          </span>
        </div>

        <div className="w-full max-w-sm mx-auto my-12">
          <div className="mb-8">
            <h1 className="font-display text-2xl sm:text-3xl font-bold tracking-tight text-slate-900 dark:text-white">
              Sign in to workspace
            </h1>
            <p className="mt-2 text-sm text-slate-600 dark:text-slate-400 leading-relaxed">
              Manage connected Facebook Pages, publish confirmed posts, inspect Graph API permissions, and reply in Messenger.
            </p>
          </div>

          <form onSubmit={submit} className="space-y-5">
            <div>
              <label
                htmlFor="login-email"
                className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5"
              >
                Admin email
              </label>
              <input
                id="login-email"
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                required
                autoComplete="username"
                placeholder="admin@example.com"
                className="w-full h-11 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 px-3.5 text-sm text-slate-900 dark:text-slate-100 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-[#0866FF]/25 focus:border-[#0866FF] transition-colors"
              />
            </div>

            <div>
              <label
                htmlFor="login-password"
                className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5"
              >
                Password
              </label>
              <div className="relative">
                <input
                  id="login-password"
                  type={showPassword ? 'text' : 'password'}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  autoComplete="current-password"
                  placeholder="Enter your password"
                  className="w-full h-11 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 pl-3.5 pr-11 text-sm text-slate-900 dark:text-slate-100 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-[#0866FF]/25 focus:border-[#0866FF] transition-colors"
                />
                <button
                  type="button"
                  onClick={() => setShowPassword((v) => !v)}
                  aria-label={showPassword ? 'Hide password' : 'Show password'}
                  className="absolute right-2 top-1/2 -translate-y-1/2 p-2 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 transition-colors cursor-pointer"
                >
                  {showPassword ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
                </button>
              </div>
            </div>

            {error && <InlineNotice tone="error">{error}</InlineNotice>}

            <button
              type="submit"
              disabled={busy}
              className="w-full h-11 inline-flex items-center justify-center gap-2 rounded-lg bg-[#0866FF] hover:bg-[#0055E0] active:scale-[0.99] text-white text-sm font-semibold transition-all disabled:opacity-60 disabled:cursor-not-allowed cursor-pointer"
            >
              <span>{busy ? 'Signing in...' : 'Sign in'}</span>
              {!busy && <ArrowRight className="w-4 h-4" />}
            </button>
          </form>

          <div className="mt-8 pt-6 border-t border-slate-200 dark:border-slate-800 flex items-start gap-2.5 text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
            <Lock className="w-3.5 h-3.5 mt-0.5 shrink-0 text-slate-400" />
            <span>
              Sessions use HttpOnly cookies and Page access tokens remain encrypted server-side using AES-256-GCM.
            </span>
          </div>
        </div>

        <div className="text-xs text-slate-400 dark:text-slate-500">
          Direct Meta Graph API proxy · Zero client-side token exposure
        </div>
      </div>

      {/* Right: Architectural Editorial Showcase Panel */}
      <div className="hidden lg:block lg:col-span-6 xl:col-span-7 relative overflow-hidden bg-slate-950">
        <img
          src="/assets/login_editorial_backdrop_1796480992385.jpg"
          alt="Frosted architectural cobalt glass panels"
          referrerPolicy="no-referrer"
          className="absolute inset-0 w-full h-full object-cover object-center opacity-90"
        />
        <div className="absolute inset-0 bg-gradient-to-t from-slate-950/90 via-slate-950/45 to-slate-950/30" />

        <div className="relative h-full flex flex-col justify-end p-12 xl:p-16 text-white">
          <div className="max-w-lg">
            <div className="inline-flex items-center gap-2 text-xs font-medium text-blue-200 mb-4">
              <ShieldCheck className="w-4 h-4" />
              <span>Owner-controlled Facebook operations</span>
            </div>
            <h2 className="font-display text-3xl xl:text-4xl font-bold tracking-tight leading-tight">
              One disciplined command center for every Facebook Page.
            </h2>
            <p className="mt-4 text-sm text-slate-300 leading-relaxed">
              Review post engagement, confirm outbound publications before they go live, audit Meta Graph scopes in real time, and manage customer Messenger threads from a single console.
            </p>

            <div className="mt-10 pt-8 border-t border-white/15 grid grid-cols-3 gap-6">
              <div>
                <div className="font-display text-lg font-bold text-white">Publishing</div>
                <div className="text-xs text-slate-300 mt-1">Two-step confirmation before posting</div>
              </div>
              <div>
                <div className="font-display text-lg font-bold text-white">Messenger</div>
                <div className="text-xs text-slate-300 mt-1">Unified split-pane customer inbox</div>
              </div>
              <div>
                <div className="font-display text-lg font-bold text-white">Permissions</div>
                <div className="text-xs text-slate-300 mt-1">Live Graph scope & token verification</div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
