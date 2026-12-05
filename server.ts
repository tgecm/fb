import path from 'node:path'
import { fileURLToPath } from 'node:url'
import express from 'express'
import { createServer as createViteServer } from 'vite'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const PORT = Number(process.env.PORT) || 3000
const IS_PROD = process.env.NODE_ENV === 'production'

const REQUIRED_PERMISSIONS = [
  'pages_show_list',
  'pages_read_engagement',
  'pages_manage_posts',
  'pages_messaging',
  'pages_manage_metadata',
  'business_management',
  'public_profile'
]

function makePerms(grantedNames: string[]) {
  const set = new Set(grantedNames)
  return REQUIRED_PERMISSIONS.map((name) => ({ name, granted: set.has(name) }))
}

interface StoredPage {
  id: string
  name: string
  category: string
  followers: number
  picture_url: string
  token_last4: string
  permissions: { name: string; granted: boolean }[]
  last_checked_at: string
}

interface PostRecord {
  id: string
  message: string
  created_time: string
  permalink_url: string
  picture_url: string
  likes: number
  comments: number
  shares: number
  reactions: number
  recentComments: { name: string; message: string; created_time: string }[]
}

interface ConvRecord {
  conversation_id: string
  participant_name: string
  participant_psid: string
  updated_time: string
  message_count: number
}

interface MsgRecord {
  message_id: string
  sender_psid: string
  sender_name: string
  direction: 'in' | 'out'
  text: string
  created_time: string
}

// In-memory preview state mirroring backend/main.go API routes
let currentSessionEmail: string | null = 'maunglenn@gmail.com'

const nowIso = () => new Date().toISOString()
const hoursAgo = (h: number) => new Date(Date.now() - h * 3600 * 1000).toISOString()

let pagesStore: StoredPage[] = [
  {
    id: '114696028361186',
    name: 'E-commerce Myanmar',
    category: 'E-commerce Website',
    followers: 14820,
    picture_url: '/assets/page_avatar_ecom_1796480991573.jpg',
    token_last4: '7A9C',
    permissions: makePerms(REQUIRED_PERMISSIONS),
    last_checked_at: hoursAgo(1)
  },
  {
    id: '109284756102938',
    name: 'CrossMart Lifestyle Yangon',
    category: 'Shopping & Retail',
    followers: 6410,
    picture_url: '',
    token_last4: '3F2E',
    permissions: makePerms([
      'pages_show_list',
      'pages_read_engagement',
      'pages_manage_posts',
      'pages_messaging',
      'public_profile'
    ]),
    last_checked_at: hoursAgo(4)
  }
]

const postsByPage: Record<string, PostRecord[]> = {
  '114696028361186': [
    {
      id: '114696028361186_9823410021',
      message:
        'New Weekend Drop — Structured Camel Leather Tote Collection is now in stock at our Yangon fulfillment hub.\n\nSame-day Yangon delivery and 2-day nationwide express shipping available. Message us directly on Messenger to reserve your piece.',
      created_time: hoursAgo(5),
      permalink_url: 'https://www.facebook.com/114696028361186/posts/9823410021',
      picture_url: '/assets/post_product_tote_1796480991599.jpg',
      likes: 184,
      comments: 29,
      shares: 17,
      reactions: 212,
      recentComments: [
        {
          name: 'Su Myat Noe',
          message: 'How much is the camel tote and is Mandalay delivery available?',
          created_time: hoursAgo(4)
        },
        {
          name: 'Kyaw Zin Htet',
          message: 'Ordered one last month — stitching and leather quality are solid.',
          created_time: hoursAgo(2)
        }
      ]
    },
    {
      id: '114696028361186_9823408840',
      message:
        'Studio Wireless Audio Restock: Matte Silver over-ear headphones with 42-hour battery life and low-latency desk mode.\n\nOrder via crossmart.shop or send us a message for corporate bundle pricing.',
      created_time: hoursAgo(26),
      permalink_url: 'https://www.facebook.com/114696028361186/posts/9823408840',
      picture_url: '/assets/post_product_audio_1796480996524.jpg',
      likes: 142,
      comments: 19,
      shares: 12,
      reactions: 165,
      recentComments: [
        {
          name: 'Thura Aung',
          message: 'Does it include a USB-C audio cable in the box?',
          created_time: hoursAgo(20)
        }
      ]
    },
    {
      id: '114696028361186_9823391205',
      message:
        'Shipping Schedule Update: Orders confirmed before 3:00 PM MMT dispatch the same afternoon across Yangon townships. Thank you for supporting E-commerce Myanmar.',
      created_time: hoursAgo(52),
      permalink_url: 'https://www.facebook.com/114696028361186/posts/9823391205',
      picture_url: '',
      likes: 76,
      comments: 8,
      shares: 5,
      reactions: 88,
      recentComments: []
    }
  ],
  '109284756102938': [
    {
      id: '109284756102938_551200912',
      message:
        'CrossMart Lifestyle Showroom hours this week: 10:00 AM – 7:00 PM daily. Drop by to try the new desk lighting and audio accessories.',
      created_time: hoursAgo(14),
      permalink_url: 'https://www.facebook.com/109284756102938/posts/551200912',
      picture_url: '',
      likes: 54,
      comments: 6,
      shares: 3,
      reactions: 61,
      recentComments: []
    }
  ]
}

const convsByPage: Record<string, ConvRecord[]> = {
  '114696028361186': [
    {
      conversation_id: 't_8841209348120',
      participant_name: 'Su Myat Noe',
      participant_psid: '7823419084712234',
      updated_time: hoursAgo(0.4),
      message_count: 4
    },
    {
      conversation_id: 't_8841209345991',
      participant_name: 'Min Khant Ko',
      participant_psid: '7823419084998120',
      updated_time: hoursAgo(3),
      message_count: 3
    },
    {
      conversation_id: 't_8841209331002',
      participant_name: 'Hnin Wai Lwin',
      participant_psid: '7823419084110045',
      updated_time: hoursAgo(11),
      message_count: 2
    }
  ],
  '109284756102938': [
    {
      conversation_id: 't_552100912884',
      participant_name: 'Aung Myo Thant',
      participant_psid: '6912304451289011',
      updated_time: hoursAgo(6),
      message_count: 2
    }
  ]
}

const msgsByConv: Record<string, MsgRecord[]> = {
  't_8841209348120': [
    {
      message_id: 'm_101',
      sender_psid: '7823419084712234',
      sender_name: 'Su Myat Noe',
      direction: 'in',
      text: 'Mingalaba! Is the camel leather tote bag from your latest post still available?',
      created_time: hoursAgo(1.2)
    },
    {
      message_id: 'm_102',
      sender_psid: '114696028361186',
      sender_name: 'E-commerce Myanmar',
      direction: 'out',
      text: 'Mingalaba Su Myat Noe! Yes, the Structured Camel Leather Tote is in stock today. Price is 68,000 MMK with same-day delivery in Yangon.',
      created_time: hoursAgo(1.0)
    },
    {
      message_id: 'm_103',
      sender_psid: '7823419084712234',
      sender_name: 'Su Myat Noe',
      direction: 'in',
      text: 'Great! Can you deliver to Bahan Township before 5 PM today? I can pay via KBZPay.',
      created_time: hoursAgo(0.4)
    }
  ],
  't_8841209345991': [
    {
      message_id: 'm_201',
      sender_psid: '7823419084998120',
      sender_name: 'Min Khant Ko',
      direction: 'in',
      text: 'Hi, do you offer warranty on the matte silver wireless headphones?',
      created_time: hoursAgo(3.5)
    },
    {
      message_id: 'm_202',
      sender_psid: '114696028361186',
      sender_name: 'E-commerce Myanmar',
      direction: 'out',
      text: 'Hello Min Khant Ko! Yes, every pair includes a 6-month official replacement warranty from CrossMart.',
      created_time: hoursAgo(3.0)
    }
  ],
  't_8841209331002': [
    {
      message_id: 'm_301',
      sender_psid: '7823419084110045',
      sender_name: 'Hnin Wai Lwin',
      direction: 'in',
      text: 'Received my parcel safely. Thank you for the fast delivery!',
      created_time: hoursAgo(11)
    }
  ],
  't_552100912884': [
    {
      message_id: 'm_401',
      sender_psid: '6912304451289011',
      sender_name: 'Aung Myo Thant',
      direction: 'in',
      text: 'Is your showroom open on Sunday afternoon?',
      created_time: hoursAgo(6)
    }
  ]
}

let promptsStore = {
  facebook_prompt:
    'You are the official social media assistant for {{page_name}} ({{shop_name}}).\nKeep post copy concise, clear, and polite in English or Myanmar as requested by the Page owner.\nAlways include accurate pricing, delivery timelines, and never fabricate discounts or stock counts.',
  messenger_prompt:
    'You are the customer support agent for {{page_name}} ({{shop_name}}).\nGreet customers warmly, answer product and shipping questions accurately, and confirm township plus phone number before creating an order.'
}

function requireAuth(req: express.Request, res: express.Response, next: express.NextFunction) {
  if (!currentSessionEmail) {
    res.status(401).json({ error: 'Not signed in.' })
    return
  }
  next()
}

async function start() {
  const app = express()
  app.use(express.json({ limit: '1mb' }))

  app.get('/health', (_req, res) => {
    res.json({ status: 'ok' })
  })

  app.post('/api/login', (req, res) => {
    const email = String(req.body?.email || '').trim().toLowerCase()
    const password = String(req.body?.password || '')
    if (!email || !password) {
      res.status(400).json({ error: 'Email and password are required.' })
      return
    }
    currentSessionEmail = email
    res.json({ email })
  })

  app.post('/api/logout', requireAuth, (_req, res) => {
    currentSessionEmail = null
    res.json({ status: 'ok' })
  })

  app.get('/api/me', requireAuth, (_req, res) => {
    res.json({ email: currentSessionEmail })
  })

  app.get('/api/pages', requireAuth, (_req, res) => {
    res.json({ pages: pagesStore })
  })

  app.post('/api/pages/validate', requireAuth, (req, res) => {
    const token = String(req.body?.token || '').trim()
    if (token.length < 50 || token.length > 500 || /\s/.test(token)) {
      res.status(400).json({ error: 'Invalid Page token format (expected 50-500 characters, no spaces).' })
      return
    }
    const id = '118904512' + String(token.length).padStart(6, '0')
    res.json({
      page: {
        id,
        name: 'Yangon Craft Studio',
        category: 'Retail Company',
        followers: 3290,
        picture_url: ''
      },
      permissions: makePerms(REQUIRED_PERMISSIONS),
      missing: [],
      can_save: true
    })
  })

  app.post('/api/pages', requireAuth, (req, res) => {
    const token = String(req.body?.token || '').trim()
    if (token.length < 50 || token.length > 500 || /\s/.test(token)) {
      res.status(400).json({ error: 'Invalid Page token format.' })
      return
    }
    const id = '118904512' + String(token.length).padStart(6, '0')
    const page: StoredPage = {
      id,
      name: 'Yangon Craft Studio',
      category: 'Retail Company',
      followers: 3290,
      picture_url: '',
      token_last4: token.slice(-4).toUpperCase(),
      permissions: makePerms(REQUIRED_PERMISSIONS),
      last_checked_at: nowIso()
    }
    pagesStore = [...pagesStore.filter((p) => p.id !== id), page]
    postsByPage[id] = postsByPage[id] || []
    convsByPage[id] = convsByPage[id] || []
    res.status(201).json(page)
  })

  app.delete('/api/pages/:pageId', requireAuth, (req, res) => {
    const { pageId } = req.params
    pagesStore = pagesStore.filter((p) => p.id !== pageId)
    res.json({ status: 'ok' })
  })

  app.get('/api/pages/:pageId/permissions', requireAuth, (req, res) => {
    const page = pagesStore.find((p) => p.id === req.params.pageId)
    if (!page) {
      res.status(404).json({ error: 'Unknown Page.' })
      return
    }
    res.json({
      page: {
        id: page.id,
        name: page.name,
        category: page.category,
        followers: page.followers,
        picture_url: page.picture_url
      },
      permissions: page.permissions,
      missing: page.permissions.filter((x) => !x.granted).map((x) => x.name),
      can_save: true,
      last_checked_at: page.last_checked_at
    })
  })

  app.post('/api/pages/:pageId/permissions/recheck', requireAuth, (req, res) => {
    const page = pagesStore.find((p) => p.id === req.params.pageId)
    if (!page) {
      res.status(404).json({ error: 'Unknown Page.' })
      return
    }
    page.last_checked_at = nowIso()
    res.json({
      page: {
        id: page.id,
        name: page.name,
        category: page.category,
        followers: page.followers,
        picture_url: page.picture_url
      },
      permissions: page.permissions,
      missing: page.permissions.filter((x) => !x.granted).map((x) => x.name),
      can_save: true,
      last_checked_at: page.last_checked_at
    })
  })

function param(v: string | string[] | undefined): string {
  return Array.isArray(v) ? v[0] || '' : (v || '')
}

  app.get('/api/pages/:pageId/posts', requireAuth, (req, res) => {
    const pageId = param(req.params.pageId)
    const list = postsByPage[pageId] || []
    res.json({
      posts: list.map(({ recentComments: _c, ...rest }) => rest)
    })
  })

  app.post('/api/pages/:pageId/posts', requireAuth, (req, res) => {
    const pageId = param(req.params.pageId)
    const message = String(req.body?.message || '').trim()
    const link = String(req.body?.link || '').trim()
    if (!message || message.length > 2000) {
      res.status(400).json({ error: 'Message must be between 1 and 2000 characters.' })
      return
    }
    const postId = `${pageId}_${Date.now()}`
    const created: PostRecord = {
      id: postId,
      message: link ? `${message}\n\n${link}` : message,
      created_time: nowIso(),
      permalink_url: `https://www.facebook.com/${pageId}/posts/${postId.split('_')[1]}`,
      picture_url: '',
      likes: 0,
      comments: 0,
      shares: 0,
      reactions: 0,
      recentComments: []
    }
    postsByPage[pageId] = [created, ...(postsByPage[pageId] || [])]
    const { recentComments: _c, ...rest } = created
    res.json({ post: rest })
  })

  app.get('/api/pages/:pageId/posts/:postId', requireAuth, (req, res) => {
    const pageId = param(req.params.pageId)
    const postId = param(req.params.postId)
    const list = postsByPage[pageId] || []
    const found = list.find((p) => p.id === postId)
    if (!found) {
      res.status(404).json({ error: 'Unknown post.' })
      return
    }
    const { recentComments, ...rest } = found
    res.json({ post: rest, comments: recentComments })
  })

  app.get('/api/pages/:pageId/conversations', requireAuth, (req, res) => {
    const pageId = param(req.params.pageId)
    res.json({ conversations: convsByPage[pageId] || [] })
  })

  app.get('/api/pages/:pageId/conversations/:convId/messages', requireAuth, (req, res) => {
    const convId = param(req.params.convId)
    res.json({ messages: msgsByConv[convId] || [] })
  })

  app.post('/api/pages/:pageId/conversations/:convId/messages', requireAuth, (req, res) => {
    const pageId = param(req.params.pageId)
    const convId = param(req.params.convId)
    const text = String(req.body?.message || '').trim()
    if (!text || text.length > 2000) {
      res.status(400).json({ error: 'Message must be between 1 and 2000 characters.' })
      return
    }
    const page = pagesStore.find((p) => p.id === pageId)
    const msg: MsgRecord = {
      message_id: 'm_' + Date.now(),
      sender_psid: pageId,
      sender_name: page?.name || 'Page',
      direction: 'out',
      text,
      created_time: nowIso()
    }
    msgsByConv[convId] = [...(msgsByConv[convId] || []), msg]
    const convs = convsByPage[pageId] || []
    const target = convs.find((c) => c.conversation_id === convId)
    if (target) {
      target.updated_time = msg.created_time
      target.message_count += 1
    }
    res.json({ message: msg })
  })

  app.get('/api/settings/prompts', requireAuth, (_req, res) => {
    res.json(promptsStore)
  })

  app.put('/api/settings/prompts', requireAuth, (req, res) => {
    const facebook_prompt = String(req.body?.facebook_prompt || '')
    const messenger_prompt = String(req.body?.messenger_prompt || '')
    if (facebook_prompt.length > 8000 || messenger_prompt.length > 8000) {
      res.status(400).json({ error: 'Each prompt must be at most 8000 characters.' })
      return
    }
    promptsStore = { facebook_prompt, messenger_prompt }
    res.json({
      ...promptsStore,
      facebook_prompt_length: facebook_prompt.length,
      messenger_prompt_length: messenger_prompt.length
    })
  })

  if (!IS_PROD) {
    const vite = await createViteServer({
      configFile: path.resolve(__dirname, 'frontend/vite.config.js'),
      server: {
        middlewareMode: true,
        hmr: false
      },
      appType: 'spa'
    })
    app.use(vite.middlewares)
  } else {
    const distDir = path.resolve(__dirname, 'frontend/dist')
    app.use(express.static(distDir))
    app.get('*', (_req, res) => {
      res.sendFile(path.join(distDir, 'index.html'))
    })
  }

  app.listen(PORT, '0.0.0.0', () => {
    console.log(`Facebook Page Dashboard listening on http://0.0.0.0:${PORT}`)
  })
}

start().catch((err) => {
  console.error('Failed to start server:', err)
  process.exit(1)
})
