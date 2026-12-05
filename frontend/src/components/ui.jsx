import { useState } from 'react'
import {
  AlertCircle,
  CheckCircle2,
  Info,
  XCircle
} from 'lucide-react'
import { getInitials } from '../api.js'

export const PERMISSION_CATALOG = [
  {
    name: 'pages_read_engagement',
    label: 'Read Page Engagement',
    description: 'Fetch Page profile details, posts, and engagement counts.',
    critical: true
  },
  {
    name: 'pages_manage_posts',
    label: 'Manage & Publish Posts',
    description: 'Publish new posts and links to the Page timeline on owner confirmation.',
    critical: true
  },
  {
    name: 'pages_messaging',
    label: 'Messenger Conversations',
    description: 'List customer inbox threads, sync messages, and send replies.',
    critical: true
  },
  {
    name: 'pages_show_list',
    label: 'List Managed Pages',
    description: 'Discover Pages associated with a Business or System User token.',
    critical: false
  },
  {
    name: 'pages_manage_metadata',
    label: 'Page Metadata & Webhooks',
    description: 'Subscribe Page webhooks and inspect Page configuration metadata.',
    critical: false
  },
  {
    name: 'business_management',
    label: 'Business Asset Access',
    description: 'Validate Business Manager System User assets and Page assignments.',
    critical: false
  },
  {
    name: 'public_profile',
    label: 'Public Profile',
    description: 'Standard baseline Graph API profile access.',
    critical: false
  }
]

export const REQUIRED_PERMISSIONS = PERMISSION_CATALOG.map((p) => p.name)

export function BrandMark({ size = 28 }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 32 32"
      fill="none"
      aria-hidden="true"
      className="shrink-0"
    >
      <rect width="32" height="32" rx="8" fill="#0866FF" />
      <path
        d="M9.5 10.5C9.5 9.67157 10.1716 9 11 9H21C21.8284 9 22.5 9.67157 22.5 10.5V15.5C22.5 16.3284 21.8284 17 21 17H14.5V23H11C10.1716 23 9.5 22.3284 9.5 21.5V10.5Z"
        fill="white"
      />
      <rect x="16.5" y="19" width="6" height="4" rx="1.25" fill="white" fillOpacity="0.65" />
    </svg>
  )
}

export function SafeImage({ src, alt, fallbackName = '', className = '', fallbackClassName = '' }) {
  const [failed, setFailed] = useState(false)

  if (!src || failed) {
    return (
      <div
        className={`flex items-center justify-center bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 font-semibold select-none ${className} ${fallbackClassName}`}
        aria-label={alt || fallbackName || 'Image placeholder'}
      >
        <span className="font-display tracking-tight text-sm">
          {getInitials(fallbackName || alt || 'FB')}
        </span>
      </div>
    )
  }

  return (
    <img
      src={src}
      alt={alt || ''}
      referrerPolicy="no-referrer"
      onError={() => setFailed(true)}
      className={className}
    />
  )
}

export function InlineNotice({ tone = 'info', title, children, action }) {
  const styles = {
    error: 'bg-red-50/80 dark:bg-red-950/30 border-red-200 dark:border-red-900/60 text-red-800 dark:text-red-200',
    success: 'bg-emerald-50/80 dark:bg-emerald-950/30 border-emerald-200 dark:border-emerald-900/60 text-emerald-800 dark:text-emerald-200',
    warning: 'bg-amber-50/80 dark:bg-amber-950/30 border-amber-200 dark:border-amber-900/60 text-amber-900 dark:text-amber-200',
    info: 'bg-slate-50 dark:bg-slate-900/70 border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300'
  }
  const Icon = tone === 'error' ? AlertCircle : tone === 'success' ? CheckCircle2 : Info

  return (
    <div
      role={tone === 'error' ? 'alert' : 'status'}
      className={`flex items-start justify-between gap-3 rounded-lg border px-4 py-3 text-sm ${styles[tone] || styles.info}`}
    >
      <div className="flex items-start gap-2.5 min-w-0">
        <Icon className="w-4 h-4 mt-0.5 shrink-0 opacity-85" />
        <div className="min-w-0 leading-relaxed">
          {title && <div className="font-semibold mb-0.5">{title}</div>}
          <div className="break-words">{children}</div>
        </div>
      </div>
      {action && <div className="shrink-0">{action}</div>}
    </div>
  )
}

export function PermissionMatrix({ permissions }) {
  const grantedSet = new Set(
    (permissions || []).filter((p) => p.granted).map((p) => p.permission || p.name)
  )

  return (
    <div className="overflow-x-auto">
      <table className="w-full text-left border-collapse">
        <thead>
          <tr className="border-b border-slate-200 dark:border-slate-800 text-xs font-medium text-slate-500 dark:text-slate-400">
            <th className="py-2.5 pr-4 font-medium">Scope</th>
            <th className="py-2.5 px-4 font-medium hidden sm:table-cell">Capability</th>
            <th className="py-2.5 px-4 font-medium">Requirement</th>
            <th className="py-2.5 pl-4 font-medium text-right">Status</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-slate-100 dark:divide-slate-800/70 text-sm">
          {PERMISSION_CATALOG.map((item) => {
            const granted = grantedSet.has(item.name)
            return (
              <tr
                key={item.name}
                className="hover:bg-slate-50/70 dark:hover:bg-slate-800/30 transition-colors"
              >
                <td className="py-3 pr-4 align-middle">
                  <div className="font-mono text-xs font-medium text-slate-900 dark:text-slate-100">
                    {item.name}
                  </div>
                  <div className="text-xs text-slate-500 dark:text-slate-400 sm:hidden mt-0.5">
                    {item.label}
                  </div>
                </td>
                <td className="py-3 px-4 align-middle hidden sm:table-cell text-slate-600 dark:text-slate-300 text-xs leading-relaxed">
                  {item.description}
                </td>
                <td className="py-3 px-4 align-middle text-xs whitespace-nowrap">
                  <span className={item.critical ? 'font-medium text-slate-900 dark:text-slate-100' : 'text-slate-500 dark:text-slate-400'}>
                    {item.critical ? 'Required' : 'Recommended'}
                  </span>
                </td>
                <td className="py-3 pl-4 align-middle text-right whitespace-nowrap">
                  {granted ? (
                    <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-emerald-700 dark:text-emerald-400">
                      <CheckCircle2 className="w-3.5 h-3.5" />
                      Granted
                    </span>
                  ) : (
                    <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-red-700 dark:text-red-400">
                      <XCircle className="w-3.5 h-3.5" />
                      Missing
                    </span>
                  )}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

export function SkeletonBlock({ className = '' }) {
  return (
    <div
      className={`animate-pulse rounded-md bg-slate-200/75 dark:bg-slate-800/80 ${className}`}
      aria-hidden="true"
    />
  )
}
