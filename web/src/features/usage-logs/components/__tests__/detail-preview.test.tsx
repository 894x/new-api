/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  flexRender,
  getCoreRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterAll, afterEach, beforeEach, expect, test, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import zh from '@/i18n/locales/zh.json'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import type { UsageLog } from '../../data/schema'
import type { LogOtherData } from '../../types'
import { useCommonLogsColumns } from '../columns/common-logs-columns'
import { MultiKeyChargeDetails } from '../dialogs/multi-key-charge-details'

vi.mock('@lobehub/icons', () => ({}))
vi.hoisted(() => {
  vi.stubGlobal('localStorage', {
    getItem: () => null,
    setItem: () => undefined,
    removeItem: () => undefined,
  })
})
afterAll(() => vi.unstubAllGlobals())

function makeLog(other: LogOtherData, type = 2): UsageLog {
  return {
    id: 1,
    user_id: 1,
    created_at: 1,
    type,
    content: '',
    username: 'user',
    token_name: 'token',
    model_name: 'wan2.5-i2v-preview',
    quota: 5000,
    prompt_tokens: 0,
    completion_tokens: 0,
    use_time: 0,
    is_stream: false,
    channel: 1,
    channel_name: '',
    token_id: 1,
    group: 'default',
    ip: '',
    other: JSON.stringify(other),
    request_id: 'req-1',
    upstream_request_id: '',
  }
}

function DetailPreview(props: {
  other: LogOtherData
  isAdmin: boolean
  requestId?: string
  type?: number
}) {
  const table = useReactTable({
    data: [
      {
        ...makeLog(props.other, props.type),
        request_id: props.requestId ?? 'req-1',
      },
    ],
    columns: useCommonLogsColumns(props.isAdmin, false),
    getCoreRowModel: getCoreRowModel(),
  })
  const cell = table
    .getRowModel()
    .rows[0].getAllCells()
    .find((item) => item.column.id === 'content')
  if (!cell) throw new Error('The log must have a content column')
  return flexRender(cell.column.columnDef.cell, cell.getContext())
}
const plugin = {
  key: 'incho',
  name: 'Incho',
  version: '1.0.1',
  author: { name: 'Plugin maintainer' },
}
const previousConfig = useSystemConfigStore.getState().config
let client: QueryClient
let i18n: ReturnType<typeof createInstance>
beforeEach(async () => {
  i18n = createInstance()
  await i18n.init({
    lng: 'en',
    resources: { en },
    interpolation: { escapeValue: false },
  })
  useSystemConfigStore
    .getState()
    .setConfig({ currency: { ...DEFAULT_CURRENCY_CONFIG } })
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(['status'], {}, { updatedAt: Date.now() + 60_000 })
  client.setQueryData(
    ['pricing', 'account', undefined],
    { data: [], vendors: [] },
    { updatedAt: Date.now() + 60_000 }
  )
})
afterEach(() => {
  client.clear()
  useSystemConfigStore.getState().setConfig(previousConfig)
})
function renderPreview(other: LogOtherData, isAdmin = true, type?: number) {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <DetailPreview other={other} isAdmin={isAdmin} type={type} />
      </QueryClientProvider>
    </I18nextProvider>
  )
  return screen.getByRole('button', { name: /./ })
}

test('shows client_gone as the stream status and preserves the committed HTTP status', async () => {
  const trigger = renderPreview({
    model_price: 0.25,
    client_status_code: 200,
    stream_status: { status: 'error', end_reason: 'client_gone' },
  })
  fireEvent.click(trigger)
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getAllByText('client_gone')).toHaveLength(2)
  expect(within(dialog).getByText('HTTP 200')).toBeVisible()
})

test.each([
  { isAdmin: true, mode: 'off', label: 'Disabled' },
  { isAdmin: true, mode: 'observe', label: 'Observe only' },
  { isAdmin: true, mode: 'enabled', label: 'Enabled' },
  { isAdmin: false, mode: 'observe', label: 'Observe only' },
])(
  'early chunk mode $mode is displayed correctly with admin access $isAdmin',
  async ({ isAdmin, mode, label }) => {
    const trigger = renderPreview(
      {
        model_price: 0.25,
        admin_info: {
          early_chunk: {
            mode,
            matched_bytes: 9000,
            input_bytes: 10000,
            samples: 100,
            probability: 0.97,
            decision_ms: 300,
            content_ms: 450,
            gap_ms: 150,
            sent: false,
            met_target: true,
            failed: false,
          },
        },
      },
      isAdmin
    )
    fireEvent.click(trigger)
    const dialog = await screen.findByRole('dialog')
    if (isAdmin) {
      expect(within(dialog).getByText('Early empty chunk')).toBeVisible()
      expect(within(dialog).getByText(label)).toBeVisible()
      expect(within(dialog).getByText('97%')).toBeVisible()
      expect(within(dialog).getByText('150 ms')).toBeVisible()
    } else {
      expect(
        within(dialog).queryByText('Early empty chunk')
      ).not.toBeInTheDocument()
    }
  }
)

test('keeps the selected log open when account pricing arrives after the click', async () => {
  const trigger = renderPreview(
    {
      is_task: true,
      billing_mode: 'tiered_expr',
      expr_b64: btoa('tier("images", u("images") * 0.25)'),
      matched_tier: 'images',
    },
    false
  )
  fireEvent.click(trigger)
  expect(await screen.findByRole('dialog')).toBeVisible()

  client.setQueryData(['pricing', 'account', undefined], {
    data: [
      {
        model_name: 'wan2.5-i2v-preview',
        billing_usage_schema: {
          images: { type: 'number', unit: 'count', unitLabel: { en: 'image' } },
        },
      },
    ],
    vendors: [],
  })
  await screen.findByText('images · images $0.25/image')
  const dialog = screen.getByRole('dialog')
  expect(within(dialog).getByText('req-1')).toBeVisible()
  fireEvent.click(within(dialog).getByRole('button', { name: 'Close' }))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: /images · images/ }))
  expect(await screen.findByRole('dialog')).toBeVisible()
})

test('keeps details open for the same log and closes them when another request replaces it', async () => {
  const other = { model_price: 0.25 }
  const wrapper = ({ children }: { children: React.ReactNode }) => (
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </I18nextProvider>
  )
  const { rerender } = render(<DetailPreview other={other} isAdmin />, {
    wrapper,
  })
  fireEvent.click(screen.getByRole('button', { name: 'Per-call · $0.25' }))
  expect(await screen.findByRole('dialog')).toBeVisible()
  rerender(<DetailPreview other={other} isAdmin />)
  expect(screen.getByRole('dialog')).toBeVisible()
  rerender(<DetailPreview other={other} isAdmin requestId='req-2' />)
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
})

test.each([
  {
    name: 'fixed expression zero price',
    other: {
      billing_mode: 'tiered_expr',
      billing_unit: 'request' as const,
      fixed_price: 0,
      matched_tier: 'free',
      expr_b64: btoa('tier("free", fixed(0))'),
    },
    expected: 'free · Per-call $0/request',
  },
  {
    name: 'fixed expression trace outside the display grammar',
    other: {
      billing_mode: 'tiered_expr',
      billing_unit: 'request' as const,
      fixed_price: 0.01,
      matched_tier: 'priority',
      expr_b64: btoa(
        'param("fast") == true ? tier("priority", fixed(0.01)) : tier("tokens", p * 2)'
      ),
    },
    expected: 'priority · Per-call $0.01/request',
  },
  {
    name: 'parsed token expression',
    other: {
      billing_mode: 'tiered_expr',
      matched_tier: 'standard',
      expr_b64: btoa('tier("standard", p * 2 + c * 10)'),
    },
    expected: 'standard · $2 / $10/M',
  },
  {
    name: 'per-call',
    other: { model_price: 0.25 },
    expected: 'Per-call · $0.25',
  },
  {
    name: 'standard',
    other: { model_ratio: 1, completion_ratio: 2 },
    expected: 'Standard · $2 / $4/M',
  },
  {
    name: 'zero price fallback',
    other: { model_price: 0, group_ratio: 1 },
    expected: 'Group Ratio 1x',
  },
  { name: 'missing price fallback', other: {}, expected: '—' },
])('$name stays visible without a plugin counter', ({ other, expected }) => {
  const preview = renderPreview({
    ...other,
    admin_info: { task_plugin: plugin },
  })
  expect(preview.textContent).toBe(expected)
})

test.each([
  {
    tier: 'standard',
    billingUnit: 'token' as const,
    fixedPrice: undefined,
    expected: 'Dynamic Pricing · standard',
  },
  {
    tier: 'long_context',
    billingUnit: 'token' as const,
    fixedPrice: undefined,
    expected: 'Dynamic Pricing · long_context',
  },
  {
    tier: 'free_small_output',
    billingUnit: 'request' as const,
    fixedPrice: 0,
    expected: 'free_small_output · Per-call $0/request',
  },
])(
  'nested expression preserves the recorded $tier settlement in the list',
  ({ tier, billingUnit, fixedPrice, expected }) => {
    const expression = `len <= 272000
      ? (c > 5
        ? tier("standard", p * 2 + c * 10 + cr * 0.1 + cc * 2.5)
        : tier("free_small_output", fixed(0)))
      : (c > 5
        ? tier("long_context", p * 5 + c * 22.5 + cr * 0.5)
        : tier("free_small_output", fixed(0)))`
    const preview = renderPreview({
      billing_mode: 'tiered_expr',
      billing_unit: billingUnit,
      fixed_price: fixedPrice,
      matched_tier: tier,
      expr_b64: btoa(expression),
    })
    expect(preview.textContent).toBe(expected)
  }
)

test.each([
  { name: 'missing expression', expr: undefined },
  { name: 'invalid encoded expression', expr: '%' },
  {
    name: 'tier absent from the parsed expression',
    expr: btoa('tier("different", p * 99 + c * 99)'),
  },
])(
  'token pricing with $name preserves the saved tier without guessing prices',
  ({ expr }) => {
    const preview = renderPreview({
      billing_mode: 'tiered_expr',
      matched_tier: 'recorded',
      expr_b64: expr,
    })
    expect(preview.textContent).toBe('Dynamic Pricing · recorded')
  }
)

test.each([false, true])(
  'dynamic pricing without a saved tier uses a localized neutral fallback for task=%s',
  async (isTask) => {
    i18n.addResourceBundle('zh', 'translation', zh.translation)
    const preview = renderPreview({
      is_task: isTask,
      billing_mode: 'tiered_expr',
      expr_b64: btoa(
        isTask
          ? 'tier("base", u("clips") * 0.25)'
          : 'tier("base", p * 2 + c * 10)'
      ),
    })
    expect(preview.textContent).toBe(
      'Dynamic Pricing · Special billing expression'
    )
    act(() => {
      void i18n.changeLanguage('zh')
    })
    expect(
      await screen.findByRole('button', { name: '动态计费 · 特殊计费表达式' })
    ).toBeVisible()
  }
)

test('top-up content_parts render in the viewer language', async () => {
  i18n.addResourceBundle('zh', 'translation', {
    'Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}':
      '在线充值成功，充值额度：{{quota}}，支付金额：{{amount}}',
  })
  await i18n.changeLanguage('zh')
  const preview = renderPreview(
    {
      content_parts: [
        {
          key: 'Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}',
          params: { quota: '$10.000000', amount: '10.00' },
        },
      ],
    },
    false,
    1
  )
  expect(preview.textContent).toBe(
    '在线充值成功，充值额度：$10.000000，支付金额：10.00'
  )
})

test('quota saturation remains first and only billing adds to the counter', () => {
  const preview = renderPreview({
    model_price: 0.25,
    admin_info: {
      task_plugin: plugin,
      quota_saturation: {
        op: 'round',
        kind: 'overflow',
        original: 3e9,
        clamped: 2147483647,
      },
    },
  })
  expect(preview.textContent).toBe('Quota clamped+1')
})

const keyCharge = {
  key_id: 'wallet-a7',
  nickname: 'Account 02',
  discount: 0.8125,
  route: 'prefix',
  concurrency: 3,
  state: 'settled',
  cost_usd: '0.08',
  charged_usd: '0.065',
  before_usd: '0.065',
  after_usd: '0',
} as const

test('key settlement is hidden from non-admins even if the response includes it', async () => {
  fireEvent.click(
    renderPreview(
      { model_price: 0.25, admin_info: { multi_key: keyCharge } },
      false
    )
  )
  const dialog = within(await screen.findByRole('dialog'))
  for (const value of [
    'wallet-a7',
    'Account 02',
    '$0.065',
    'Upstream key settlement',
  ]) {
    expect(dialog.queryByText(value)).not.toBeInTheDocument()
  }
})

test('admins see the key routing and actual charge in the current system currency', async () => {
  fireEvent.click(
    renderPreview({ model_price: 0.25, admin_info: { multi_key: keyCharge } })
  )
  const dialog = within(await screen.findByRole('dialog'))
  const field = (name: string) => dialog.getByText(name).nextElementSibling
  expect(field('Key ID')).toHaveTextContent('wallet-a7')
  expect(field('Key remark')).toHaveTextContent('Account 02')
  expect(field('Routing reason')).toHaveTextContent('Prefix cache routing')
  expect(field('Concurrency at dispatch')).toHaveTextContent(/^3$/)
  expect(field('Cost multiplier')).toHaveTextContent('8.125 / 10')
  expect(field('Key charge')).toHaveTextContent('$0.065')
  act(() => {
    useSystemConfigStore.getState().setConfig({
      currency: {
        ...DEFAULT_CURRENCY_CONFIG,
        quotaDisplayType: 'CNY',
        usdExchangeRate: 7,
      },
    })
  })
  expect(field('Upstream cost')).toHaveTextContent('¥0.56')
  expect(field('Key charge')).toHaveTextContent('¥0.455')
  expect(field('Balance before charge')).toHaveTextContent('¥0.455')
  expect(field('Balance after charge')).toHaveTextContent(/^¥0$/)
})

test('a pending key charge never displays an invented balance or zero cost', async () => {
  fireEvent.click(
    renderPreview({
      model_price: 0.25,
      admin_info: {
        multi_key: { key_id: 'wallet-a7', discount: 1, state: 'pending' },
      },
    })
  )
  const dialog = within(await screen.findByRole('dialog'))
  expect(dialog.getByText('Awaiting settlement')).toBeVisible()
  for (const label of ['Upstream cost', 'Key charge', 'Balance after charge']) {
    expect(dialog.queryByText(label)).not.toBeInTheDocument()
  }
})

test('changing the interface language preserves small key charges in custom currency', async () => {
  useSystemConfigStore.getState().setConfig({
    currency: {
      ...DEFAULT_CURRENCY_CONFIG,
      quotaDisplayType: 'CUSTOM',
      customCurrencySymbol: 'Cr',
      customCurrencyExchangeRate: 3,
    },
  })
  render(
    <I18nextProvider i18n={i18n}>
      <MultiKeyChargeDetails
        charge={{ ...keyCharge, charged_usd: '0.000000001' }}
      />
    </I18nextProvider>
  )
  for (const language of [
    'zhCN',
    'zhTW',
    'fr',
    'ru',
    'ja',
    'vi',
    'en',
    'bad_locale',
  ]) {
    i18n.addResourceBundle(language, 'translation', {
      'Key charge': 'Key charge',
    })
    await act(async () => {
      await i18n.changeLanguage(language)
    })
    const decimal = ['fr', 'ru', 'vi'].includes(language) ? ',' : '.'
    const amount =
      language === 'bad_locale'
        ? (3e-9).toLocaleString(undefined, { maximumFractionDigits: 9 })
        : `0${decimal}000000003`
    expect(screen.getByText('Key charge').nextElementSibling).toHaveTextContent(
      `Cr ${amount}`
    )
  }
})

test.each([true, false])(
  'plugin information in the opened dialog respects admin=%s',
  async (isAdmin) => {
    const preview = renderPreview(
      { model_price: 0.25, admin_info: { task_plugin: plugin } },
      isAdmin
    )
    expect(preview.textContent).toBe('Per-call · $0.25')
    fireEvent.click(preview)
    const dialog = within(await screen.findByRole('dialog'))
    if (isAdmin) {
      expect(dialog.getByText('Incho')).toBeVisible()
      expect(dialog.getByText('1.0.1')).toBeVisible()
      expect(dialog.getByText('Plugin maintainer')).toBeVisible()
    } else {
      expect(dialog.queryByText('Incho')).not.toBeInTheDocument()
      expect(dialog.queryByText('Plugin maintainer')).not.toBeInTheDocument()
    }
  }
)

test.each([
  {
    expression: 'tier("music", u("clips") * 0.25)',
    tier: 'music',
    expected: 'music · clips $0.25/unit',
  },
  {
    expression:
      'u("mode") == "pro" ? tier("pro", u("seconds") * 0.8) : tier("std", u("seconds") * 0.4)',
    tier: 'pro',
    expected: 'pro · seconds $0.8/second',
  },
  {
    expression: 'tier("tokens", u("tokens") * 9.8 / 1000000)',
    tier: 'tokens',
    expected: 'tokens · tokens $9.8/1M token',
  },
  {
    expression: 'tier("free", u("clips") * 0)',
    tier: 'free',
    expected: 'free · clips $0/unit',
  },
  {
    expression: 'tier("mixed", 0.1 + u("clips") * 0.25 + u("units") * 0.14)',
    tier: 'mixed',
    expected:
      'mixed · clips $0.25/unit · units $0.14/credit · Additional charge $0.1/request',
  },
])(
  'task expression $tier shows its recorded unit price',
  ({ expression, tier, expected }) => {
    client.setQueryData(['pricing', 'account', undefined], {
      data: [
        {
          model_name: 'wan2.5-i2v-preview',
          billing_expr: 'tier("current", u("clips") * 99)',
          billing_usage_schema: {
            clips: { type: 'number', unit: 'count' },
            seconds: { type: 'number', unit: 'second' },
            tokens: { type: 'number', unit: 'token' },
            units: { type: 'number', unit: 'credit' },
            mode: { enum: ['pro', 'std'] },
          },
        },
      ],
      vendors: [],
    })
    const preview = renderPreview({
      is_task: true,
      billing_mode: 'tiered_expr',
      expr_b64: Buffer.from(expression).toString('base64'),
      matched_tier: tier,
      model_price: 0,
      admin_info: { task_plugin: plugin },
    })
    expect(preview.textContent).toBe(expected)
  }
)

test('task log prices use localized unit labels from pricing metadata', async () => {
  client.setQueryData(['pricing', 'account', undefined], {
    data: [
      {
        model_name: 'wan2.5-i2v-preview',
        billing_usage_schema: {
          images: {
            type: 'number',
            unit: 'count',
            unitLabel: { en: 'image', zh: '张' },
          },
        },
      },
    ],
    vendors: [],
  })
  const preview = renderPreview({
    is_task: true,
    billing_mode: 'tiered_expr',
    expr_b64: btoa('tier("images", u("images") * 0.25)'),
    matched_tier: 'images',
  })
  expect(preview).toHaveTextContent('images · images $0.25/image')
  act(() => {
    void i18n.changeLanguage('zh-CN')
  })
  expect(
    await screen.findByRole('button', { name: /images · images .*张/ })
  ).toHaveTextContent('images · images $0.25/张')
})

test('task log prices select the executing provider’s schema', () => {
  client.setQueryData(['pricing', 'account', undefined], {
    data: [
      {
        model_name: 'wan2.5-i2v-preview',
        billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
        billing_plugin_variants: [
          {
            plugin_key: 'beta',
            plugin_name: 'Beta',
            billing_expr: 'tier("images", u("images") * 0.25)',
            billing_usage_schema: {
              images: {
                type: 'number',
                unit: 'count',
                unitLabel: { en: 'image' },
              },
            },
          },
        ],
      },
    ],
    vendors: [],
  })
  const preview = renderPreview({
    is_task: true,
    billing_mode: 'tiered_expr',
    expr_b64: btoa('tier("images", u("images") * 0.25)'),
    matched_tier: 'images',
    admin_info: {
      task_plugin: { key: 'beta', name: 'Beta', version: '1.0.0' },
    },
  })
  expect(preview).toHaveTextContent('images · images $0.25/image')
})

test.each(['missing schema', 'unsupported expression', 'unknown tier'])(
  'task pricing with %s preserves the saved tier without guessing prices',
  (scenario) => {
    if (scenario !== 'missing schema') {
      client.setQueryData(['pricing', 'account', undefined], {
        data: [
          {
            model_name: 'wan2.5-i2v-preview',
            billing_usage_schema: { clips: { type: 'number', unit: 'count' } },
          },
        ],
        vendors: [],
      })
    }
    const expression =
      scenario === 'unsupported expression'
        ? 'tier("music", max(u("clips"), 1) * 0.25)'
        : 'tier("music", u("clips") * 0.25)'
    const preview = renderPreview({
      is_task: true,
      billing_mode: 'tiered_expr',
      expr_b64: Buffer.from(expression).toString('base64'),
      matched_tier: scenario === 'unknown tier' ? 'old' : 'music',
    })
    expect(preview.textContent).toBe(
      `Dynamic Pricing · ${scenario === 'unknown tier' ? 'old' : 'music'}`
    )
  }
)
