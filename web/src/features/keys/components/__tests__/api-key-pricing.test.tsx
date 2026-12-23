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
import { cleanup, render, screen, within } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'

import { Accordion } from '@/components/ui/accordion'
import type { PricingModel } from '@/features/pricing/types'

import type { useApiKeyPricingData } from '../../hooks/use-api-key-pricing'
import { ApiKeyModelPriceItem } from '../api-key-model-price-item'

vi.mock('@visactor/react-vchart', () => ({ VChart: () => null }))

const i18n = createInstance()
await i18n.init({
  lng: 'en',
  resources: { en: { translation: {} } },
  initAsync: false,
})

const pricing = {
  usableGroup: { default: { desc: 'Default', ratio: 1 } },
  groupRatio: { default: 1 },
  priceRate: 1,
  usdExchangeRate: 7.3,
} as unknown as ReturnType<typeof useApiKeyPricingData>

function renderPrice(model: PricingModel) {
  return render(
    <I18nextProvider i18n={i18n}>
      <Accordion defaultValue={[model.model_name]}>
        <ApiKeyModelPriceItem
          entry={{ model, groups: ['default'], specialGroups: [] }}
          pricing={pricing}
          ratioFormatter={new Intl.NumberFormat('en')}
        />
      </Accordion>
    </I18nextProvider>
  )
}

afterEach(cleanup)

it('shows time-based discounts alongside the model and group prices', () => {
  renderPrice({
    id: 1,
    model_name: 'deepseek-v4.1-flash-1017',
    quota_type: 0,
    model_ratio: 1,
    completion_ratio: 1,
    enable_groups: ['default'],
    billing_mode: 'tiered_expr',
    billing_expr:
      '(tier("base", p * 0.27397260274 + c * 1.095890410959 + cr * 0.005479452055)) * (hour("Asia/Shanghai") >= 0 && hour("Asia/Shanghai") < 9 && weekday("Asia/Shanghai") >= 1 && weekday("Asia/Shanghai") < 6 ? 0.5 : 1) * (weekday("Asia/Shanghai") == 0 ? 0.5 : 1)',
  })

  expect(screen.getByText('Base Price')).toBeVisible()
  expect(screen.getByText('Pricing by Group')).toBeVisible()
  expect(screen.getByText('Conditional multipliers')).toBeVisible()
  const rules = screen.getByText('Conditional multipliers').parentElement
  if (!rules) throw new Error('Conditional multiplier rules are missing')
  expect(within(rules).getAllByText('0.5x')).toHaveLength(2)
})

it('shows pricing tier details for models with context-length tiers', () => {
  renderPrice({
    id: 2,
    model_name: 'tiered-model',
    quota_type: 0,
    model_ratio: 1,
    completion_ratio: 1,
    enable_groups: ['default'],
    billing_mode: 'tiered_expr',
    billing_expr:
      'len <= 32000 ? tier("short", p * 2 + c * 8) : tier("long", p * 4 + c * 16)',
  })

  expect(screen.getByText('Pricing by Group')).toBeVisible()
  expect(screen.getByText('Tiered price table')).toBeVisible()
})

it('does not show provider rates or a fallback amount for a task without public pricing', () => {
  renderPrice({
    id: 3,
    model_name: 'video',
    quota_type: 0,
    model_ratio: 37.5,
    model_price_unset: true,
    completion_ratio: 1,
    enable_groups: ['default'],
    billing_plugin_variants: [
      {
        plugin_key: 'vendor',
        plugin_name: 'Private vendor',
        billing_expr: 'tier("vendor", u("seconds") * 0.45)',
        billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
      },
    ],
  })
  expect(
    screen.queryByRole('tab', { name: 'Private vendor' })
  ).not.toBeInTheDocument()
  expect(screen.queryByText(/0\.45|37\.5|\$75/)).not.toBeInTheDocument()
  expect(screen.getAllByText('Not configured').length).toBeGreaterThan(0)
})

it('uses the quoted Key group price without a conflicting base price or group multiplier', () => {
  renderPrice({
    id: 5,
    model_name: 'group-image',
    quota_type: 1,
    model_price: 7.5,
    model_ratio: 1,
    completion_ratio: 1,
    enable_groups: ['default'],
    group_ratio: { default: 3 },
    group_model_prices: [
      { group: 'default', model: 'group-image', unit: 'image', price: 0.08 },
    ],
  })

  expect(screen.getByText(/Group Pricing/)).toBeVisible()
  expect(screen.getByText(/0\.08.*Per image/)).toBeVisible()
  expect(
    screen.queryByText(/3x|Group ratio|Base Price|7\.5|0\.24/)
  ).not.toBeInTheDocument()
})

it('shows the customer image price and overrides without applying a ratio again', () => {
  renderPrice({
    id: 4,
    model_name: 'image',
    quota_type: 1,
    model_price: 7.5,
    model_ratio: 1,
    completion_ratio: 1,
    enable_groups: ['default'],
    group_ratio: { default: 0.5 },
    group_model_prices: [
      {
        group: 'default',
        customer_fixed: true,
        model: 'image',
        unit: 'image',
        price: 0.15,
        tiers: [
          { when: { size: '1024x1024', quality: 'high' }, price: 0.21 },
          {
            when: { size: 'auto', quality: 'low' },
            price: 0.19,
            unit: 'request',
          },
        ],
      },
    ],
  })

  expect(screen.getByText(/Fixed price/)).toBeVisible()
  expect(screen.queryByText(/0\.5x|Group ratio|7\.5/)).not.toBeInTheDocument()
  expect(screen.getByText('default · Base Price')).toBeVisible()
  expect(screen.queryByText('Base Price')).not.toBeInTheDocument()
  expect(screen.getByText(/0\.15.*Per image/)).toBeVisible()
  expect(screen.getByText(/quality: high · size: 1024x1024/)).toBeVisible()
  expect(screen.getByText(/0\.21.*Per image/)).toBeVisible()
  expect(screen.getByText(/0\.19.*Per request/)).toBeVisible()
})

it('does not advertise omitted base prices as free on a customer quote', () => {
  renderPrice({
    id: 6,
    model_name: 'video',
    quota_type: 1,
    model_price: 7.5,
    model_ratio: 1,
    completion_ratio: 1,
    enable_groups: ['default'],
    group_ratio: { default: 0.5 },
    group_model_prices: [
      {
        group: 'default',
        model: 'video',
        unit: 'second',
        price: 0,
        price_unset: true,
        customer_fixed: true,
        tiers: [{ when: { resolution: '720P' }, price: 0.4 }],
      },
    ],
  })
  expect(screen.getAllByText(/Per second/)).toHaveLength(1)
  expect(screen.getByText(/0\.4.*Per second/)).toBeVisible()
  expect(screen.getByText(/resolution: 720P/)).toBeVisible()
})
