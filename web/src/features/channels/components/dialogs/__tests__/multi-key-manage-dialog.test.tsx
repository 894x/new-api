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
  act,
  cleanup,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { useEffect, type ReactNode } from 'react'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { toIntlLocale } from '@/i18n/languages'
import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'
import {
  useSystemConfigStore,
  DEFAULT_CURRENCY_CONFIG,
} from '@/stores/system-config-store'

import { useKeyCurrency } from '../../../hooks/use-key-currency'
import {
  channelSchema,
  type KeyStatus,
  type MultiKeyStatusResponse,
  type MultiKeyUpdate,
} from '../../../types'
import { ChannelsProvider, useChannels } from '../../channels-provider'
import { MultiKeyManageDialog } from '../multi-key-manage-dialog'

const originalAuth = useAuthStore.getState().auth
const originalConfig = useSystemConfigStore.getState().config
const channel = channelSchema.parse({
  id: 42,
  name: 'Test channel',
  type: 1,
  key: '',
  status: 1,
  created_time: 1,
  test_time: 2,
  response_time: 3,
  balance_updated_time: 4,
  channel_info: { is_multi_key: true, multi_key_size: 2 },
})
let client: QueryClient
let data: MultiKeyStatusResponse['data']
let updates: MultiKeyUpdate[]
let reject = false
let failRead = false

function Harness() {
  const { setCurrentRow } = useChannels()
  useEffect(() => setCurrentRow(channel), [setCurrentRow])
  return <MultiKeyManageDialog open onOpenChange={vi.fn()} />
}

async function setup() {
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={client}>
      <TooltipProvider>
        <ChannelsProvider>
          <Harness />
        </ChannelsProvider>
      </TooltipProvider>
    </QueryClientProvider>
  )
  await screen.findByText('Key list')
  return user
}

beforeEach(() => {
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  useAuthStore.setState({
    auth: {
      ...originalAuth,
      user: { id: 1, username: 'root', role: ROLE.SUPER_ADMIN },
    },
  })
  useSystemConfigStore.getState().setConfig({
    currency: {
      ...DEFAULT_CURRENCY_CONFIG,
      quotaDisplayType: 'CNY',
      usdExchangeRate: 7.2,
    },
  })
  updates = []
  reject = false
  failRead = false
  const first: KeyStatus = {
    index: 0,
    key_id: 'id-a',
    remark: 'Main account',
    key_preview: '••••1234',
    status: 1,
    balance_usd: '10',
    balance_enabled: true,
    reserved_usd: '0',
    consumed_usd: '1',
    recharged_usd: '11',
    discount: 0.75,
    max_concurrency: 10,
    concurrency: 10,
  }
  data = {
    keys: [
      first,
      {
        ...first,
        index: 1,
        key_id: 'id-b',
        remark: 'Backup',
        key_preview: '••••7777',
        balance_usd: '1',
        reserved_usd: '1',
        concurrency: 0,
      },
    ],
    total: 2,
    total_count: 2,
    available_count: 0,
    balance_tracked: true,
    enabled_count: 2,
    manual_disabled_count: 0,
    auto_disabled_count: 0,
    page: 1,
    page_size: 10,
    total_pages: 1,
    mode: 'random',
    prefix_enabled: true,
    release_on_submit: false,
    balance_usd: '11',
    consumed_usd: '2',
    concurrency: 10,
    max_concurrency: 20,
  }
  vi.spyOn(api, 'post').mockImplementation(async (url, body) => {
    expect(url).toBe('/api/channel/multi_key/manage')
    const request = body as { channel_id: number } & (
      | MultiKeyUpdate
      | { action: 'get_key_status' | 'get_key_history' }
    )
    expect(request.channel_id).toBe(42)
    if (
      failRead &&
      (request.action === 'get_key_status' ||
        request.action === 'get_key_history')
    ) {
      failRead = false
      return { data: { success: false, message: 'Read failed' } }
    }
    if (request.action === 'get_key_status') {
      return { data: { success: true, data } }
    }
    if (request.action === 'get_key_history') {
      return {
        data: {
          success: true,
          data: {
            items: [
              {
                id: 1,
                type: 'recharge',
                amount_usd: '5',
                balance_usd: '10',
                operator_id: 8,
                created_at: 100,
                note: 'Payment received',
              },
            ],
            total: 1,
          },
        },
      }
    }
    updates.push(request as MultiKeyUpdate)
    if (reject) return { data: { success: false, message: 'Rejected' } }
    if (request.action === 'recharge_keys') {
      data = {
        ...data,
        keys: data.keys.map((k) =>
          request.key_ids.includes(k.key_id)
            ? {
                ...k,
                balance_usd: String(
                  Number(k.balance_usd) + Number(request.amount_usd)
                ),
              }
            : k
        ),
      }
    }
    return { data: { success: true } }
  })
})
afterEach(() => {
  cleanup()
  client.clear()
  vi.restoreAllMocks()
  useAuthStore.setState({ auth: originalAuth })
  useSystemConfigStore.setState({ config: originalConfig })
})

test('saving local currency, fractional multiplier and concurrency requires confirmation and an exact expected balance', async () => {
  const user = await setup()
  const balance = screen.getByLabelText('Available balance (CNY)')
  expect(balance).toHaveValue('72')
  expect(screen.getAllByText('Concurrency full').length).toBeGreaterThan(0)
  expect(screen.getByText('Balance exhausted')).toBeVisible()
  fireEvent.change(balance, { target: { value: '144' } })
  fireEvent.change(screen.getByLabelText('Cost multiplier'), {
    target: { value: '7.501' },
  })
  fireEvent.change(screen.getByLabelText('Concurrency limit'), {
    target: { value: '15' },
  })
  await user.click(screen.getByRole('button', { name: 'Save configuration' }))
  const dialog = await screen.findByRole('alertdialog')
  expect(updates).toHaveLength(0)
  await user.click(within(dialog).getByRole('button', { name: 'Continue' }))
  await waitFor(() => expect(updates).toHaveLength(1))
  expect(updates[0]).toMatchObject({
    action: 'configure_keys',
    key_ids: ['id-a'],
    balance_usd: '20.000000000',
    expected_balance_usd: '10',
    discount: 0.7501,
    max_concurrency: 15,
    operation_id: expect.any(String),
  })
  expect(updates[0]).not.toHaveProperty('enabled')
})

test('switching the selected key targets a single wallet and a retry reuses the operation id', async () => {
  const user = await setup()
  await user.click(screen.getByRole('button', { name: /Backup/ }))
  await user.click(screen.getByRole('tab', { name: 'Top up' }))
  fireEvent.change(screen.getByLabelText('Top-up amount (CNY)'), {
    target: { value: '36' },
  })
  await user.type(screen.getByLabelText('Top-up note'), 'Q1')
  await user.click(screen.getByRole('button', { name: 'Confirm top-up' }))
  const dialog = await screen.findByRole('alertdialog')
  reject = true
  await user.click(within(dialog).getByRole('button', { name: 'Continue' }))
  await waitFor(() => expect(updates).toHaveLength(1))
  expect(updates[0]).toMatchObject({
    action: 'recharge_keys',
    key_ids: ['id-b'],
    amount_usd: '5.000000000',
    note: 'Q1',
  })
  reject = false
  await user.click(within(dialog).getByRole('button', { name: 'Continue' }))
  await waitFor(() => expect(updates).toHaveLength(2))
  expect(updates[1]).toEqual(updates[0])
  await waitFor(() =>
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  )
  expect(screen.queryByText('Balance exhausted')).not.toBeInTheDocument()
  await user.click(screen.getByRole('tab', { name: 'Details' }))
  expect(await screen.findByText('Payment received')).toBeVisible()
  expect(screen.getByText(/\+¥36/)).toBeVisible()
})

test('batch edits deduplicate repeated credentials and leave unspecified balances and multipliers unchanged', async () => {
  data.keys.push({ ...data.keys[0], index: 2 })
  const user = await setup()
  await user.click(screen.getByRole('button', { name: 'Batch settings' }))
  await user.click(screen.getByRole('checkbox', { name: 'Select all' }))
  fireEvent.change(screen.getByLabelText('Concurrency limit'), {
    target: { value: '0' },
  })
  await user.click(screen.getByRole('button', { name: 'Save configuration' }))
  await user.click(await screen.findByRole('button', { name: 'Continue' }))
  await waitFor(() => expect(updates).toHaveLength(1))
  expect(updates[0]).toEqual({
    channel_id: 42,
    action: 'configure_keys',
    key_ids: ['id-a', 'id-b'],
    max_concurrency: 0,
    operation_id: expect.any(String),
  })
})

test('updating routing preserves the other channel policies', async () => {
  const user = await setup()
  await user.click(
    screen.getByRole('switch', { name: 'Prioritize prefix cache' })
  )
  await user.click(await screen.findByRole('button', { name: 'Continue' }))
  await waitFor(() => expect(updates).toHaveLength(1))
  expect(updates[0]).toMatchObject({
    action: 'configure_routing',
    mode: 'random',
    prefix_enabled: false,
    release_on_submit: false,
  })
})

test('a read-only operator cannot change funding or routing and can review key history', async () => {
  useAuthStore.setState({
    auth: {
      ...originalAuth,
      user: { id: 1, username: 'operator', role: ROLE.ADMIN },
    },
  })
  const user = await setup()
  expect(screen.queryByRole('tab', { name: 'Top up' })).not.toBeInTheDocument()
  expect(screen.getByLabelText('Cost multiplier')).toBeDisabled()
  expect(screen.queryByText('Batch settings')).not.toBeInTheDocument()
  await user.click(screen.getByRole('tab', { name: 'Details' }))
  expect(await screen.findByText('Payment received')).toBeVisible()
})

test('changing system currency revalues an unsaved top-up and rejects a zero amount', async () => {
  const user = await setup()
  await user.click(screen.getByRole('tab', { name: 'Top up' }))
  fireEvent.change(screen.getByLabelText('Top-up amount (CNY)'), {
    target: { value: '36' },
  })
  act(() =>
    useSystemConfigStore.getState().setConfig({
      currency: {
        ...DEFAULT_CURRENCY_CONFIG,
        quotaDisplayType: 'CUSTOM',
        customCurrencyExchangeRate: 3,
        customCurrencySymbol: '¤',
      },
    })
  )
  const amount = screen.getByLabelText('Top-up amount (¤)')
  expect(amount).toHaveValue('15')
  fireEvent.change(amount, { target: { value: '0' } })
  await user.click(screen.getByRole('button', { name: 'Confirm top-up' }))
  expect(await screen.findByText('Invalid key balance amount')).toBeVisible()
  expect(updates).toHaveLength(0)
})

test('a malformed paste replaces the last valid top-up and cannot authorize a credit', async () => {
  const user = await setup()
  await user.click(screen.getByRole('tab', { name: 'Top up' }))
  const field = screen.getByLabelText('Top-up amount (CNY)')
  fireEvent.change(field, { target: { value: '72' } })
  fireEvent.change(field, { target: { value: '1e9000' } })
  expect(field).toHaveValue('1e9000')
  expect(field).toHaveAttribute('aria-invalid', 'true')
  expect(screen.getByRole('button', { name: 'Confirm top-up' })).toBeDisabled()
  fireEvent.change(field, { target: { value: '99999999999' } })
  await user.click(screen.getByRole('button', { name: 'Confirm top-up' }))
  expect(await screen.findByText('Invalid key balance amount')).toBeVisible()
  expect(updates).toEqual([])
})

test('adjusting a balance during a refresh retains the original expected amount', async () => {
  const user = await setup()
  const field = screen.getByLabelText('Available balance (CNY)')
  fireEvent.change(field, { target: { value: '216' } })
  data = {
    ...data,
    keys: [{ ...data.keys[0], balance_usd: '11' }, data.keys[1]],
  }
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  await screen.findByText('¥79.2', { selector: 'td' })
  expect(field).toHaveValue('216')
  await user.click(screen.getByRole('button', { name: 'Save configuration' }))
  await user.click(await screen.findByRole('button', { name: 'Continue' }))
  await waitFor(() =>
    expect(updates[0]).toMatchObject({
      expected_balance_usd: '10',
      balance_usd: '30.000000000',
    })
  )
})

test('an empty result has no editable key or top-up controls', async () => {
  data = { ...data, keys: [], total: 0, total_count: 0 }
  await setup()
  expect(screen.getByText('No keys found')).toBeVisible()
  expect(screen.queryByRole('tab', { name: 'Top up' })).not.toBeInTheDocument()
  expect(screen.queryByLabelText('Key remark')).not.toBeInTheDocument()
})

test('key amounts and three-digit cost multipliers react to the interface language and invalid locale fallback', async () => {
  const instance = createInstance()
  await instance.init({ lng: 'en', fallbackLng: false, resources: {} })
  const { result } = renderHook(() => useKeyCurrency(), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <I18nextProvider i18n={instance}>{children}</I18nextProvider>
    ),
  })
  for (const [language, locale] of [
    ['zhCN', 'zh-CN'],
    ['zhTW', 'zh-TW'],
    ['fr', 'fr'],
    ['ru', 'ru'],
    ['ja', 'ja'],
    ['vi', 'vi'],
    ['en', 'en'],
    ['bad_locale!', undefined],
  ] as const) {
    await act(async () => {
      await instance.changeLanguage(language)
    })
    expect(result.current.money('115.633333333')).toBe(
      new Intl.NumberFormat(toIntlLocale(locale), {
        style: 'currency',
        currency: 'CNY',
        currencyDisplay: 'narrowSymbol',
        minimumFractionDigits: 0,
        maximumFractionDigits: 4,
      }).format(832.56)
    )
    expect(result.current.money('0.000000001')).toContain('000000007')
    expect(result.current.discount(0.7501)).toContain(
      new Intl.NumberFormat(toIntlLocale(locale), {
        maximumFractionDigits: 3,
      }).format(7.501)
    )
  }
})

test('loading retries and a successful top-up leave a manually disabled key disabled', async () => {
  data.keys[1] = { ...data.keys[1], status: 2, reason: 'Scheduled maintenance' }
  const user = await setup()
  await user.click(screen.getByRole('button', { name: /Backup/ }))
  failRead = true
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  await user.click(await screen.findByRole('button', { name: 'Retry' }))
  await waitFor(() =>
    expect(screen.queryByText('Read failed')).not.toBeInTheDocument()
  )
  expect(screen.getByText(/Scheduled maintenance/)).toBeVisible()
  await user.click(screen.getByRole('tab', { name: 'Top up' }))
  await user.click(screen.getByRole('button', { name: '¥100' }))
  await user.click(screen.getByRole('button', { name: 'Confirm top-up' }))
  await user.click(await screen.findByRole('button', { name: 'Continue' }))
  await waitFor(() =>
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  )
  expect(updates).toHaveLength(1)
  expect(updates[0]).toMatchObject({
    action: 'recharge_keys',
    key_ids: ['id-b'],
  })
  expect(updates[0]).not.toHaveProperty('enabled')
  failRead = true
  await user.click(screen.getByRole('tab', { name: 'Details' }))
  await user.click(await screen.findByRole('button', { name: 'Retry' }))
  expect(await screen.findByText('Payment received')).toBeVisible()
  expect(screen.getByText(/Scheduled maintenance/)).toBeVisible()
  await user.click(screen.getByRole('tab', { name: 'Configuration' }))
  expect(screen.getByRole('switch', { name: 'Enabled' })).not.toBeChecked()
})
