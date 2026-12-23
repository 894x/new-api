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
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { ModelRoutingOverridesEditor } from '../model-routing-overrides-editor'

const i18n = createInstance()
await i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { translation: {} } },
})

type ApiGet = (
  url: string,
  config?: { params?: Record<string, unknown> }
) => Promise<{ data: unknown }>
type MockableApi = { get: ApiGet }

const apiClient = api as unknown as MockableApi
const originalGet = apiClient.get
let queryClient: QueryClient | null = null

function installRoutingFixture(): void {
  apiClient.get = async () => ({
    data: {
      success: true,
      data: [
        {
          channel_id: 7,
          effective_rpm: 5,
          effective_tpm: 2000,
          capacity: {
            rpm: 3,
            tpm: 1100,
            reserved: 200,
            rpm_next: 21,
            tpm_next: 15,
          },
          channel_name: 'Enabled channel',
          channel_type: 1,
          channel_status: 1,
          model: 'public-model',
          default_priority: 5,
          default_weight: 100,
          priority_override: null,
          weight_override: null,
          effective_priority: 5,
          effective_weight: 100,
          default_cost_discount: 0.3,
          cost_discount_override: null,
          effective_cost_discount: 0.3,
          cost_discount_source: 'channel',
        },
        {
          channel_id: 8,
          channel_name: 'Disabled channel',
          channel_type: 1,
          channel_status: 2,
          model: 'public-model',
          default_priority: 0,
          default_weight: 0,
          priority_override: null,
          weight_override: null,
          effective_priority: 0,
          effective_weight: 0,
        },
      ],
    },
  })
}

function renderEditor(): void {
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <I18nextProvider i18n={i18n}>
        <ModelRoutingOverridesEditor model='public-model' />
      </I18nextProvider>
    </QueryClientProvider>
  )
}

afterEach(() => {
  vi.restoreAllMocks()
  apiClient.get = originalGet
  useAuthStore.getState().auth.setUser(null)
  useSystemConfigStore
    .getState()
    .setConfig({ currency: DEFAULT_CURRENCY_CONFIG })
  queryClient?.clear()
  queryClient = null
})

describe('model routing overrides editor', () => {
  test('aligns channel cost, priority, weight and capacity controls even with extra usage lines', async () => {
    installRoutingFixture()
    useAuthStore
      .getState()
      .auth.setUser({ id: 1, username: 'root', role: ROLE.SUPER_ADMIN })
    renderEditor()
    const channel = await screen.findByRole('row', { name: /Enabled channel/ })
    expect(channel).toHaveClass('[&>td]:align-top')
    expect(screen.getByText('Enabled channel')).toHaveClass(
      'min-h-8',
      'items-center'
    )
    expect(screen.getByText('Reserved 200')).toBeVisible()
    expect(
      screen.getByRole('button', {
        name: 'Conditional pricing · Enabled channel',
      })
    ).toBeVisible()
  })

  test('shows live usage, pending tokens and available capacity against saved limits while editing', async () => {
    installRoutingFixture()
    useAuthStore
      .getState()
      .auth.setUser({ id: 1, username: 'root', role: ROLE.SUPER_ADMIN })
    renderEditor()
    const input = await screen.findByRole('spinbutton', {
      name: 'RPM · Enabled channel',
    })
    fireEvent.change(input, { target: { value: '20' } })
    expect(screen.getByText('Used 3 · Available 2')).toBeVisible()
    expect(screen.getByText('Used 900 · Available 900')).toBeVisible()
    expect(screen.getByText('Reserved 200')).toBeVisible()
    expect(screen.getByText('Next release in 15s')).toBeVisible()
    apiClient.get = async () => {
      throw new Error('offline')
    }
    await queryClient?.refetchQueries()
    await waitFor(() =>
      expect(screen.getAllByText('Usage unavailable')).toHaveLength(2)
    )
    expect(input).toHaveValue(20)
    expect(screen.queryByText('Reserved 200')).toBeNull()
  })

  test('changing to a per-second price in the custom site currency clears the old discount and saves the USD price', async () => {
    useSystemConfigStore.getState().setConfig({
      currency: {
        ...DEFAULT_CURRENCY_CONFIG,
        quotaDisplayType: 'CUSTOM',
        customCurrencySymbol: '€',
        customCurrencyExchangeRate: 2,
      },
    })
    installRoutingFixture()
    useAuthStore
      .getState()
      .auth.setUser({ id: 1, username: 'root', role: ROLE.SUPER_ADMIN })
    const patch = vi
      .spyOn(api, 'patch')
      .mockResolvedValue({ data: { success: true, data: [] } })
    renderEditor()
    const mode = await screen.findByRole('combobox', {
      name: 'Pricing mode · Enabled channel',
    })
    fireEvent.change(
      screen.getByLabelText('Upstream cost discount · Enabled channel'),
      { target: { value: '0.5' } }
    )
    const user = userEvent.setup()
    expect(mode).toHaveTextContent('Discount ratio')
    await user.click(mode)
    await user.click(await screen.findByRole('option', { name: 'Per Second' }))
    const amount = screen.getByLabelText('Unit price (€) · Enabled channel')
    expect(amount).toHaveValue(null)
    const save = screen.getByRole('button', { name: 'Save routing overrides' })
    expect(save).toBeDisabled()
    fireEvent.change(amount, { target: { value: '0.25' } })
    fireEvent.click(save)
    await waitFor(() =>
      expect(patch).toHaveBeenCalledWith(
        '/api/channel/model-routing-overrides',
        expect.objectContaining({
          overrides: [
            expect.objectContaining({
              cost_unit_override: 'per_second',
              cost_price_override: 0.125,
              preserve_routing: true,
              cost_discount_override: null,
            }),
          ],
        }),
        expect.anything()
      )
    )
  })

  test('saves fractional cost discounts, rejects invalid input and resets to channel inheritance', async () => {
    installRoutingFixture()
    useAuthStore
      .getState()
      .auth.setUser({ id: 1, username: 'root', role: ROLE.SUPER_ADMIN })
    const patch = vi
      .spyOn(api, 'patch')
      .mockResolvedValue({ data: { success: true, data: [] } })
    renderEditor()
    const input = await screen.findByRole('spinbutton', {
      name: 'Upstream cost discount · Enabled channel',
    })
    expect(input).toHaveAttribute('placeholder', 'Inherit (0.3)')
    fireEvent.change(input, { target: { value: '1.1' } })
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(
      screen.getByRole('button', { name: 'Save routing overrides' })
    ).toBeDisabled()
    fireEvent.change(input, { target: { value: '0.003125' } })
    expect(screen.getByText('Effective: 0.003125')).toBeVisible()
    fireEvent.click(
      screen.getByRole('button', { name: 'Reset · Enabled channel' })
    )
    expect(input).toHaveValue(null)
    expect(screen.getByText('Effective: 0.3')).toBeVisible()
    fireEvent.change(input, { target: { value: '0.003125' } })
    fireEvent.click(
      screen.getByRole('button', { name: 'Save routing overrides' })
    )
    await waitFor(() =>
      expect(patch).toHaveBeenCalledWith(
        '/api/channel/model-routing-overrides',
        expect.objectContaining({
          overrides: [
            expect.objectContaining({ cost_discount_override: 0.003125 }),
          ],
        }),
        expect.anything()
      )
    )
  })
  test('shows enabled channels by default and reveals disabled channels after selecting all', async () => {
    installRoutingFixture()
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'root',
      role: ROLE.SUPER_ADMIN,
    })

    renderEditor()

    await waitFor(() => {
      expect(screen.getByText('Enabled channel')).toBeInTheDocument()
    })
    expect(screen.queryByText('Disabled channel')).toBeNull()
    expect(screen.getByRole('button', { name: 'Enabled' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )

    fireEvent.click(screen.getByRole('button', { name: 'All' }))

    expect(screen.getByText('Disabled channel')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'All' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )
  })
})

test('edits capacity inheritance and explicit zero with accessible field errors', async () => {
  installRoutingFixture()
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'root', role: ROLE.SUPER_ADMIN })
  renderEditor()
  const rpm = await screen.findByRole('spinbutton', {
    name: 'RPM · Enabled channel',
  })
  const tpm = screen.getByRole('spinbutton', { name: 'TPM · Enabled channel' })
  fireEvent.change(rpm, { target: { value: '0' } })
  fireEvent.change(tpm, { target: { value: '-1' } })
  expect(tpm).toHaveAttribute('aria-invalid', 'true')
  fireEvent.click(
    screen.getByRole('button', { name: 'Reset · Enabled channel' })
  )
  expect(rpm).toHaveValue(null)
  expect(tpm).toHaveValue(null)
  expect(tpm).toHaveAttribute('aria-invalid', 'false')
})
