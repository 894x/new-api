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
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { updateGroupPricingOptions, updateSystemOption } from '../../api'
import { SettingsPageProvider } from '../../components/settings-page-context'
import { RatioSettingsCard } from '../ratio-settings-card'

vi.mock('@/features/channels/api', () => ({
  getEnabledModels: vi.fn().mockResolvedValue({
    success: true,
    data: ['gpt-5'],
  }),
}))

vi.mock('../../api', () => ({
  resetModelRatios: vi.fn(),
  updateGroupPricingOptions: vi.fn(),
  updateSystemOption: vi.fn(),
}))

vi.mock('../group-ratio-visual-editor', () => ({
  GroupRatioVisualEditor: () => <div>Group ratio editor</div>,
}))

vi.mock('../group-special-usable-editor', () => ({
  GroupSpecialUsableRulesEditor: () => <div>Special usable rules</div>,
}))

const modelDefaults = {
  ModelPrice: '{}',
  ModelRatio: '{}',
  CacheRatio: '{}',
  CreateCacheRatio: '{}',
  CompletionRatio: '{}',
  ImageRatio: '{}',
  AudioRatio: '{}',
  AudioCompletionRatio: '{}',
  ExposeRatioEnabled: false,
  BillingMode: '{}',
  BillingExpr: '{}',
  PluginBillingExpr: '{}',
}

const groupDefaults = {
  GroupRatio: '{"premium":1}',
  TopupGroupRatio: '{}',
  UserUsableGroups: '{}',
  GroupGroupRatio: '{}',
  AutoGroups: '[]',
  MaxTokenAutoGroups: 5,
  DefaultUseAutoGroup: false,
  GroupSpecialUsableGroup: '{}',
  ModelTieredRatios: '{}',
}

function renderRatioSettingsCard(
  modelTieredRatios: string,
  groupModelPrices = '[]'
) {
  const queryClient = new QueryClient({
    defaultOptions: {
      mutations: { retry: false },
      queries: { retry: false },
    },
  })
  const actionsContainer = document.createElement('div')
  actionsContainer.dataset.ratioSettingsActions = 'true'
  document.body.appendChild(actionsContainer)

  render(
    <QueryClientProvider client={queryClient}>
      <SettingsPageProvider actionsContainer={actionsContainer}>
        <RatioSettingsCard
          modelDefaults={modelDefaults}
          groupDefaults={{
            ...groupDefaults,
            ModelTieredRatios: modelTieredRatios,
            GroupModelPrices: groupModelPrices,
          }}
          toolPricesDefault='{}'
          visibleTabs={['groups']}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )

  return queryClient
}

describe('ratio settings card tiered-discount persistence', () => {
  const originalCurrency = useSystemConfigStore.getState().config.currency

  test('saves a direct per-second video price in the group pricing update', async () => {
    const user = userEvent.setup()
    renderRatioSettingsCard(
      '{}',
      JSON.stringify([
        {
          group: 'premium',
          model: 'video-fixture',
          unit: 'second',
          resolution: '1080p',
          price: 0.35,
        },
      ])
    )
    fireEvent.change(
      screen.getByRole('textbox', { name: 'Unit price (USD)' }),
      { target: { value: '0.45' } }
    )
    await user.click(
      screen.getByRole('button', { name: 'Save group settings' })
    )
    await waitFor(() =>
      expect(updateGroupPricingOptions).toHaveBeenCalledTimes(1)
    )
    const [request] = vi.mocked(updateGroupPricingOptions).mock.calls[0]
    expect(JSON.parse(request.group_model_prices ?? '[]')).toEqual([
      {
        group: 'premium',
        model: 'video-fixture',
        unit: 'second',
        resolution: '1080p',
        price: 0.45,
      },
    ])
  })

  test.each([
    { type: 'CNY' as const, label: 'CNY', entered: '2.4' },
    { type: 'CUSTOM' as const, label: '€', entered: '2.4' },
  ])(
    'displays and saves direct group prices in the site currency $label',
    async ({ type, label, entered }) => {
      const user = userEvent.setup()
      useSystemConfigStore.getState().setConfig({
        currency: {
          ...DEFAULT_CURRENCY_CONFIG,
          quotaDisplayType: type,
          usdExchangeRate: 8,
          customCurrencyExchangeRate: 8,
          customCurrencySymbol: '€',
        },
      })
      renderRatioSettingsCard(
        '{}',
        JSON.stringify([
          {
            group: 'premium',
            model: 'video-fixture',
            unit: 'second',
            resolution: '1080p',
            price: 0.125,
          },
        ])
      )
      const price = screen.getByRole('textbox', {
        name: `Unit price (${label})`,
      })
      expect(price).toHaveValue('1')
      await user.clear(price)
      await user.type(price, entered)
      expect(price).toHaveValue(entered)
      await user.click(
        screen.getByRole('button', { name: 'Save group settings' })
      )
      await waitFor(() =>
        expect(updateGroupPricingOptions).toHaveBeenCalledTimes(1)
      )
      const [request] = vi.mocked(updateGroupPricingOptions).mock.calls[0]
      expect(JSON.parse(request.group_model_prices ?? '[]')).toEqual([
        {
          group: 'premium',
          model: 'video-fixture',
          unit: 'second',
          resolution: '1080p',
          price: 0.3,
        },
      ])
    }
  )

  test('group settings omit retired resource pool controls in visual and JSON modes', async () => {
    const user = userEvent.setup()
    renderRatioSettingsCard('{}')
    expect(screen.queryByText('Model channel pools')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Switch to JSON' }))
    expect(
      screen.queryByRole('textbox', { name: 'Model channel pools' })
    ).not.toBeInTheDocument()
  })
  beforeEach(() => {
    useSystemConfigStore
      .getState()
      .setConfig({ currency: DEFAULT_CURRENCY_CONFIG })
    vi.mocked(updateGroupPricingOptions).mockResolvedValue({
      success: true,
      message: '',
    })
    vi.mocked(updateSystemOption).mockResolvedValue({
      success: true,
      message: '',
    })
  })

  afterEach(() => {
    useSystemConfigStore.getState().setConfig({ currency: originalCurrency })
    document.querySelector('[data-ratio-settings-actions]')?.remove()
    vi.clearAllMocks()
  })

  test('preserves raw duplicate keys from defaults so JSON mode can repair them', async () => {
    const user = userEvent.setup()
    const policy =
      '{"enabled":false,"effective_from":1788192000,"effective_until":null,"timezone":"UTC","tiers":[{"min_monthly_original_quota":0,"ratio":1}]}'
    const rawValue = `{"premium":{"gpt-5":${policy}},"premium":{"claude-sonnet-4":${policy}}}`

    renderRatioSettingsCard(rawValue)

    expect(
      screen.getByText(
        'Tiered discount JSON cannot be shown visually. Switch to JSON mode to fix it.'
      )
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Switch to JSON' }))

    expect(
      screen.getByRole('textbox', { name: 'Monthly tiered discounts' })
    ).toHaveValue(rawValue)
  })

  test('shows a legacy valid value as canonical wrapper JSON', async () => {
    const user = userEvent.setup()
    const policy = {
      enabled: false,
      effective_from: 1_788_192_000,
      effective_until: null,
      timezone: 'UTC',
      tiers: [{ min_monthly_original_quota: 0, ratio: 1 }],
    }
    renderRatioSettingsCard(JSON.stringify({ premium: { 'gpt-5': policy } }))

    await user.click(screen.getByRole('button', { name: 'Switch to JSON' }))

    const value = screen.getByRole('textbox', {
      name: 'Monthly tiered discounts',
    })
    expect(JSON.parse((value as HTMLTextAreaElement).value)).toEqual({
      premium: {
        progress_basis: 'original',
        models: { 'gpt-5': policy },
      },
    })
  })

  test('documents the canonical wrapper and charged progress in JSON mode', async () => {
    const user = userEvent.setup()
    renderRatioSettingsCard('{}')

    await user.click(screen.getByRole('button', { name: 'Switch to JSON' }))

    expect(
      screen.getByText(
        'Canonical shape: { group: { progress_basis, models } }. Use progress_basis: "charged" to advance thresholds by the high-precision settled amount after the current tier discount; "original" uses the original model price.'
      )
    ).toBeInTheDocument()
  })

  test('atomically replaces referenced pricing groups and tiered policies', async () => {
    vi.mocked(updateGroupPricingOptions).mockResolvedValue({
      success: true,
      message: '',
    })
    const user = userEvent.setup()
    renderRatioSettingsCard(
      JSON.stringify({
        premium: {
          'gpt-5': {
            enabled: false,
            effective_from: 1_788_192_000,
            effective_until: null,
            timezone: 'UTC',
            tiers: [{ min_monthly_original_quota: 0, ratio: 1 }],
          },
        },
      })
    )
    await user.click(screen.getByRole('button', { name: 'Switch to JSON' }))

    fireEvent.input(screen.getByRole('textbox', { name: 'Group ratios' }), {
      target: { value: '{"replacement":1.2}' },
    })
    fireEvent.input(
      screen.getByRole('textbox', { name: 'Monthly tiered discounts' }),
      {
        target: {
          value:
            '{"replacement":{"gpt-5":{"enabled":false,"effective_from":1788192000,"effective_until":null,"timezone":"UTC","tiers":[{"min_monthly_original_quota":0,"ratio":0.8}]}}}',
        },
      }
    )
    await user.click(
      screen.getByRole('button', { name: 'Save group settings' })
    )

    await waitFor(() =>
      expect(updateGroupPricingOptions).toHaveBeenCalledTimes(1)
    )
    expect(updateSystemOption).not.toHaveBeenCalled()
    const request = vi.mocked(updateGroupPricingOptions).mock.calls[0]?.[0]
    expect(JSON.parse(request?.group_ratio ?? '{}')).toEqual({
      replacement: 1.2,
    })
    expect(JSON.parse(request?.model_tiered_ratios ?? '{}')).toEqual({
      replacement: {
        progress_basis: 'original',
        models: {
          'gpt-5': {
            enabled: false,
            effective_from: 1_788_192_000,
            effective_until: null,
            timezone: 'UTC',
            tiers: [{ min_monthly_original_quota: 0, ratio: 0.8 }],
          },
        },
      },
    })
  })

  test('disables group save while the atomic pricing update is pending', async () => {
    let finishRequest:
      | ((value: { success: boolean; message: string }) => void)
      | undefined
    vi.mocked(updateGroupPricingOptions).mockImplementation(
      () =>
        new Promise((resolve) => {
          finishRequest = resolve
        })
    )
    const user = userEvent.setup()
    renderRatioSettingsCard('{}')
    await user.click(screen.getByRole('button', { name: 'Switch to JSON' }))
    fireEvent.input(screen.getByRole('textbox', { name: 'Group ratios' }), {
      target: { value: '{"premium":0.9}' },
    })

    const save = screen.getByRole('button', { name: 'Save group settings' })
    await user.click(save)

    await waitFor(() =>
      expect(updateGroupPricingOptions).toHaveBeenCalledOnce()
    )
    expect(save).toBeDisabled()
    finishRequest?.({ success: true, message: '' })
  })

  test('keeps partial-failure drafts and invalidates options only after a complete retry', async () => {
    vi.mocked(updateSystemOption)
      .mockResolvedValueOnce({ success: false, message: 'rejected' })
      .mockResolvedValue({ success: true, message: '' })
    const user = userEvent.setup()
    const queryClient = renderRatioSettingsCard('{}')
    const invalidateQueries = vi.spyOn(queryClient, 'invalidateQueries')
    await user.click(screen.getByRole('button', { name: 'Switch to JSON' }))
    const groupRatio = screen.getByRole('textbox', { name: 'Group ratios' })
    const topupRatio = screen.getByRole('textbox', {
      name: 'Top-up group ratios',
    })
    const tieredRatios = screen.getByRole('textbox', {
      name: 'Monthly tiered discounts',
    })
    const nextTieredRatios =
      '{"premium":{"gpt-5":{"enabled":false,"effective_from":1788192000,"effective_until":null,"timezone":"UTC","tiers":[{"min_monthly_original_quota":0,"ratio":1}]}}}'

    fireEvent.input(groupRatio, { target: { value: '{"premium":0.9}' } })
    fireEvent.input(topupRatio, { target: { value: '{"premium":1.1}' } })
    fireEvent.input(tieredRatios, { target: { value: nextTieredRatios } })
    await user.click(
      screen.getByRole('button', { name: 'Save group settings' })
    )

    await waitFor(() => expect(updateSystemOption).toHaveBeenCalledTimes(1))
    expect(updateGroupPricingOptions).toHaveBeenCalledTimes(1)
    expect(invalidateQueries).not.toHaveBeenCalled()
    expect(groupRatio).toHaveValue('{"premium":0.9}')
    expect(topupRatio).toHaveValue('{"premium":1.1}')
    expect(tieredRatios).toHaveValue(nextTieredRatios)

    await user.click(
      screen.getByRole('button', { name: 'Save group settings' })
    )

    await waitFor(() => expect(updateSystemOption).toHaveBeenCalledTimes(2))
    expect(updateGroupPricingOptions).toHaveBeenCalledTimes(1)
    expect(
      vi.mocked(updateSystemOption).mock.calls.map(([request]) => request.key)
    ).toEqual(['TopupGroupRatio', 'TopupGroupRatio'])
    expect(invalidateQueries).toHaveBeenCalledTimes(1)
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: ['system-options'],
    })
    const pricingRequest = vi.mocked(updateGroupPricingOptions).mock
      .calls[0]?.[0]
    expect(JSON.parse(pricingRequest?.model_tiered_ratios ?? '{}')).toEqual({
      premium: {
        progress_basis: 'original',
        models: {
          'gpt-5': {
            enabled: false,
            effective_from: 1_788_192_000,
            effective_until: null,
            timezone: 'UTC',
            tiers: [{ min_monthly_original_quota: 0, ratio: 1 }],
          },
        },
      },
    })
  })

  test('keeps network-failure drafts without invalidating and retries from the failed field', async () => {
    vi.mocked(updateSystemOption)
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue({ success: true, message: '' })
    const user = userEvent.setup()
    const queryClient = renderRatioSettingsCard('{}')
    const invalidateQueries = vi.spyOn(queryClient, 'invalidateQueries')
    await user.click(screen.getByRole('button', { name: 'Switch to JSON' }))
    const groupRatio = screen.getByRole('textbox', { name: 'Group ratios' })
    const topupRatio = screen.getByRole('textbox', {
      name: 'Top-up group ratios',
    })

    fireEvent.input(groupRatio, { target: { value: '{"premium":0.8}' } })
    fireEvent.input(topupRatio, { target: { value: '{"premium":1.2}' } })
    await user.click(
      screen.getByRole('button', { name: 'Save group settings' })
    )

    await waitFor(() => expect(updateSystemOption).toHaveBeenCalledTimes(1))
    expect(updateGroupPricingOptions).toHaveBeenCalledTimes(1)
    expect(invalidateQueries).not.toHaveBeenCalled()
    expect(groupRatio).toHaveValue('{"premium":0.8}')
    expect(topupRatio).toHaveValue('{"premium":1.2}')

    await user.click(
      screen.getByRole('button', { name: 'Save group settings' })
    )

    await waitFor(() => expect(updateSystemOption).toHaveBeenCalledTimes(2))
    expect(updateGroupPricingOptions).toHaveBeenCalledTimes(1)
    expect(
      vi.mocked(updateSystemOption).mock.calls.map(([request]) => request.key)
    ).toEqual(['TopupGroupRatio', 'TopupGroupRatio'])
    expect(invalidateQueries).toHaveBeenCalledTimes(1)
  })
})
