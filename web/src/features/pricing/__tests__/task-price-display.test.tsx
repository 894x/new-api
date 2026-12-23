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
import { act, render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { CachedPriceCell } from '../components/cached-price-cell'
import { DynamicPricingBreakdown } from '../components/dynamic-pricing-breakdown'
import { ModelBillingModeBadge } from '../components/model-billing-mode-badge'
import { ModelCard } from '../components/model-card'
import {
  GroupPricingSection,
  ModelDetailsContent,
} from '../components/model-details'
import { ModelPriceCell } from '../components/model-price-cell'
import { getTaskPricingDisplayTiers } from '../lib/task-matrix-display'
import {
  hasSimpleTaskPricing,
  taskPriceLabel,
  taskEnumLabel,
  taskPricingConditions,
  taskUsageUnitLabel,
} from '../lib/task-price-display'
import type { PricingModel, BillingUsageSchema } from '../types'

vi.mock('@visactor/react-vchart', () => ({ VChart: () => null }))

it('shows the selected billing group video prices without reapplying its multiplier', () => {
  const video: PricingModel = {
    id: 1,
    model_name: 'video-fixture',
    quota_type: 1,
    model_ratio: 0,
    completion_ratio: 0,
    model_price: 1,
    enable_groups: ['basic', 'premium'],
    group_ratio: { basic: 1, premium: 0.5 },
    group_model_prices: [
      {
        group: 'basic',
        model: 'video-fixture',
        resolution: '1080p',
        unit: 'second',
        price: 0.45,
      },
      {
        group: 'premium',
        model: 'video-fixture',
        unit: 'second',
        price: 0.25,
      },
      {
        group: 'premium',
        model: 'video-fixture',
        resolution: '1080p',
        unit: 'second',
        price: 0.35,
      },
    ],
  }
  render(
    <ModelPriceCell model={video} options={{ selectedGroup: 'premium' }} />
  )
  expect(screen.getByText('Base Price')).toBeVisible()
  expect(screen.queryByText('Default')).not.toBeInTheDocument()
  expect(screen.getByText(/\$0\.25.*Per second/)).toBeVisible()
  expect(screen.getByText('1080p')).toBeVisible()
  expect(screen.getByText(/\$0\.35.*Per second/)).toBeVisible()
  expect(screen.queryByText(/0\.45|0\.175/)).not.toBeInTheDocument()
})

it('shows direct and inherited Key group rates together on cards and in both price columns', () => {
  const mixed: PricingModel = {
    id: 2,
    model_name: 'mixed-prices',
    quota_type: 0,
    model_ratio: 2,
    completion_ratio: 2,
    cache_ratio: 0.1,
    enable_groups: ['direct', 'inherited'],
    group_ratio: { direct: 0.01, inherited: 0.5 },
    group_model_prices: [
      { model: 'mixed-prices', group: 'direct', unit: 'image', price: 0.35 },
    ],
  }
  const view = render(
    <>
      <ModelCard model={mixed} onClick={vi.fn()} tokenUnit='M' />
      <ModelPriceCell
        model={mixed}
        options={{ selectedGroup: 'all', tokenUnit: 'M' }}
      />
      <CachedPriceCell
        model={mixed}
        options={{ selectedGroup: 'all', tokenUnit: 'M' }}
      />
      <ModelBillingModeBadge model={mixed} />
    </>
  )
  expect(screen.getAllByText(/\$0\.35.*Per image/)).toHaveLength(2)
  expect(screen.getAllByText('inherited')).toHaveLength(3)
  expect(screen.getAllByText('2')).toHaveLength(2)
  expect(screen.getAllByText('4')).toHaveLength(2)
  expect(screen.getByText('$0.2')).toBeVisible()
  expect(screen.getByText('Pricing by Group')).toBeVisible()
  expect(view.container).not.toHaveTextContent('0.004')
  view.rerender(
    <>
      <ModelPriceCell model={mixed} options={{ selectedGroup: 'direct' }} />
      <CachedPriceCell model={mixed} options={{ selectedGroup: 'direct' }} />
      <ModelBillingModeBadge model={mixed} selectedGroup='direct' />
    </>
  )
  expect(screen.getByText('Per image')).toBeVisible()
  expect(screen.getByText(/\$0\.35.*Per image/)).toBeVisible()
  expect(view.container).not.toHaveTextContent('inherited')
  expect(view.container).not.toHaveTextContent('$0.2')
  view.rerender(
    <ModelPriceCell
      model={mixed}
      options={{ selectedGroup: 'inherited', tokenUnit: 'M' }}
    />
  )
  expect(screen.getByText('2')).toBeVisible()
  expect(screen.queryByText(/0\.35/)).not.toBeInTheDocument()
})

it('shows an explicit free request price alongside token prices with distinct units', () => {
  render(
    <DynamicPricingBreakdown
      billingExpr='len < 1000 ? tier("free", fixed(0)) : tier("tokens", p * 2 + c * 8)'
      matchedTierLabel='free'
    />
  )
  expect(screen.getAllByText('$0/request').length).toBeGreaterThan(0)
  expect(screen.getAllByText('Input / 1M token').length).toBeGreaterThan(0)
  expect(screen.getAllByText('Price per request').length).toBeGreaterThan(0)
})

it('renders weekday and hour conditions as time windows instead of expression source', () => {
  const condition =
    'weekday("Asia/Shanghai") >= 1 && weekday("Asia/Shanghai") <= 5 && ((hour("Asia/Shanghai") >= 9 && hour("Asia/Shanghai") < 12) || (hour("Asia/Shanghai") >= 14 && hour("Asia/Shanghai") < 18))'
  render(
    <DynamicPricingBreakdown
      billingExpr={`${condition} ? tier("peak", p * 3 + c * 9 + cr * 0.1) : tier("off_peak", p * 1.5 + c * 4.5 + cr * 0.05)`}
    />
  )
  expect(
    screen.getAllByText('Mon–Fri 09:00–12:00 or 14:00–18:00 (Asia/Shanghai)')
      .length
  ).toBeGreaterThan(0)
  expect(
    screen.getAllByText(
      'Outside these times: Mon–Fri 09:00–12:00 or 14:00–18:00 (Asia/Shanghai)'
    ).length
  ).toBeGreaterThan(0)
  expect(screen.queryByText(/weekday\(/)).not.toBeInTheDocument()
})

const model: PricingModel = {
  id: 1,
  model_name: 'incho_music',
  quota_type: 0,
  model_ratio: 1,
  completion_ratio: 1,
  enable_groups: ['default'],
  billing_mode: 'tiered_expr',
  billing_expr: 'tier("music", u("clips") * 0.22)',
  billing_usage_schema: {
    clips: {
      type: 'number',
      unit: 'count',
      description: { en: 'Song generation unit price', zh: '生成歌曲单价' },
    },
    action: {
      enum: ['music'],
      enumLabels: { music: { en: 'Generate songs', zh: '生成歌曲' } },
      description: { en: 'Generate songs', zh: '生成歌曲' },
    },
  },
}
const clients: QueryClient[] = []

function renderCatalogDetails(
  item: PricingModel,
  groupRatio: Record<string, number> = { default: 2 }
) {
  const client = new QueryClient()
  clients.push(client)
  client.setQueryData(['perf-metrics', item.model_name], {
    success: true,
    data: {
      groups: ['default', 'pool'].map((group) => ({
        group,
        series: [],
        success_rate: 100,
        avg_tps: 10,
        avg_latency_ms: 500,
        avg_ttft_ms: 100,
      })),
    },
  })
  return render(
    <QueryClientProvider client={client}>
      <ModelDetailsContent
        model={item}
        groupRatio={groupRatio}
        usableGroup={Object.fromEntries(
          Object.entries(groupRatio).map(([group, ratio]) => [
            group,
            { desc: group, ratio },
          ])
        )}
        endpointMap={{}}
        priceRate={1}
        usdExchangeRate={1}
        tokenUnit='M'
      />
    </QueryClientProvider>
  )
}

it('quotes legacy image fees per delivered image and applies the group ratio once', () => {
  const image: PricingModel = {
    id: 3,
    model_name: 'gpt-image-1',
    quota_type: 1,
    model_ratio: 0,
    completion_ratio: 0,
    model_price: 0.0115,
    billing_mode: 'tiered_expr',
    billing_expr: 'tier("image", fixed(0.0115)) * image_count',
    enable_groups: ['default'],
    group_ratio: { default: 0.5 },
  }
  const { container } = renderCatalogDetails(image)
  expect(container).toHaveTextContent('0.00575')
  expect(container).toHaveTextContent(/image/i)
  expect(container).not.toHaveTextContent(
    /0\.0115|Per request|Special billing expression/
  )
})

it('shows the same three Wan video tiers used by the output-seconds meter', () => {
  const { container } = renderCatalogDetails({
    ...model,
    model_name: 'wan3.0-video',
    model_ratio: 0.02,
    group_ratio: { default: 2 },
    billing_expr:
      'u("resolution") == "480P" ? tier("480P", u("seconds") * 0.01) : u("resolution") == "720P" ? tier("720P", u("seconds") * 0.02) : tier("1080P", u("seconds") * 0.04)',
    billing_usage_schema: {
      seconds: { type: 'number', unit: 'second' },
      resolution: { enum: ['480P', '720P', '1080P'] },
    },
  })
  for (const amount of ['$0.02', '$0.04', '$0.08']) {
    expect(container).toHaveTextContent(amount)
  }
  expect(container).not.toHaveTextContent(
    /Special billing expression|Per request/
  )
})

it('shows only eligible Key group prices, taking direct prices before model ratios', async () => {
  const user = userEvent.setup()
  renderCatalogDetails(
    {
      ...model,
      enable_groups: ['default', 'vip', 'pool', 'auto'],
      group_ratio: { default: 0.5, vip: 0.25, pool: 1 },
      group_model_prices: [
        {
          model: model.model_name,
          group: 'vip',
          resolution: '1080p',
          unit: 'second',
          price: 0.35,
        },
        {
          model: model.model_name,
          group: 'pool',
          unit: 'request',
          price: 0.01,
        },
      ],
    },
    { default: 2, vip: 1, auto: 1, disabled: 1 }
  )
  expect(screen.getByText('default')).toBeVisible()
  expect(screen.getByText('$0.11')).toBeVisible()
  expect(screen.getByText('vip · 1080p')).toBeVisible()
  expect(screen.getByText(/\$0\.35.*Per second/)).toBeVisible()
  expect(
    screen.queryByText(
      /pool|disabled|Auto Group Chain|Base Price|Direct group model prices/i
    )
  ).not.toBeInTheDocument()
  expect(screen.queryByText(/\$0\.(01|055|22|44)\b/)).not.toBeInTheDocument()
  await user.click(screen.getByRole('tab', { name: 'Performance' }))
  expect(screen.getByText('default')).toBeVisible()
  expect(screen.queryByText('pool')).not.toBeInTheDocument()
  await user.click(screen.getByRole('tab', { name: 'API' }))
  expect(screen.getByText('default')).toBeVisible()
  expect(screen.queryByText('pool')).not.toBeInTheDocument()
})

it('applies each Key group multiplier to the model list price regardless of upstream prices', () => {
  renderCatalogDetails(
    {
      ...model,
      enable_groups: ['all'],
      billing_plugin_variants: ['Alpha', 'Beta'].map((name, index) => ({
        plugin_key: name.toLowerCase(),
        plugin_name: name,
        billing_expr:
          index === 0
            ? 'tier("alpha", u("seconds") * 0.4)'
            : 'tier("beta", u("seconds") * 0.8)',
        billing_usage_schema: {
          seconds: {
            type: 'number',
            unit: 'second',
            description: 'Video unit price',
          },
        },
        billing_usage_examples: [
          { label: `${name} sample`, facts: { seconds: 5 } },
        ],
      })),
    },
    { default: 2, vip: 0.5 }
  )
  expect(
    screen.queryByRole('tablist', { name: 'Provider' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByText(/Alpha|Beta|providers|Base Price/i)
  ).not.toBeInTheDocument()
  expect(screen.getByText('default')).toBeVisible()
  expect(screen.getByText('$0.44')).toBeVisible()
  expect(screen.getByText('vip')).toBeVisible()
  expect(screen.getByText('$0.11')).toBeVisible()
  expect(screen.queryByText(/\$.*–|Video unit price/)).not.toBeInTheDocument()
})

it('shows group token prices and applicable discounts without unadjusted tiers', () => {
  renderCatalogDetails({
    ...model,
    billing_usage_schema: undefined,
    billing_expr:
      '(tier("base", p * 3 + c * 7)) * (weekday("Asia/Shanghai") == 0 ? 0.5 : 1)',
  })
  expect(screen.getByText('$6')).toBeVisible()
  expect(screen.getByText('$14')).toBeVisible()
  expect(screen.getByText('Conditional multipliers')).toBeVisible()
  expect(screen.getByText('0.5x')).toBeVisible()
  expect(
    screen.queryByText(/Tiered price table|\$3$|\$7$|Base Price/)
  ).not.toBeInTheDocument()
})

it('keeps a zero Key group multiplier for per-request models', () => {
  renderCatalogDetails(
    {
      ...model,
      quota_type: 1,
      model_price: 0.5,
      billing_mode: undefined,
      billing_expr: undefined,
      billing_usage_schema: undefined,
      enable_groups: ['default', 'vip'],
    },
    { default: 0, vip: 3 }
  )
  expect(screen.getByRole('row', { name: /default/ })).toHaveTextContent('$0')
  expect(screen.getByRole('row', { name: /vip/ })).toHaveTextContent('$1.5')
  expect(
    screen.queryByRole('columnheader', { name: 'Ratio' })
  ).not.toBeInTheDocument()
  expect(screen.queryByText('$0.5')).not.toBeInTheDocument()
})

it('ignores even a single channel override when a model list price exists', () => {
  renderCatalogDetails({
    ...model,
    billing_plugin_variants: [
      {
        plugin_key: 'alpha',
        plugin_name: 'Alpha',
        billing_expr: 'tier("alpha", u("seconds") * 0.3)',
        billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
        billing_usage_examples: [
          { label: 'Alpha sample', facts: { seconds: 5 } },
        ],
      },
    ],
  })
  expect(screen.getByText('$0.44')).toBeVisible()
  expect(screen.queryByText(/Alpha|Base Price|\$0\.6/i)).not.toBeInTheDocument()
})

it('shows no fallback price or hidden group when no Key group is eligible', () => {
  renderCatalogDetails({
    ...model,
    enable_groups: ['pool'],
    group_model_prices: [
      { model: model.model_name, group: 'pool', unit: 'request', price: 0.1 },
    ],
  })
  expect(
    screen.getByText(/This model is not available in any group/)
  ).toBeVisible()
  expect(screen.queryByText(/pool|\$/)).not.toBeInTheDocument()
})

it('retains a free direct price and marks other groups unconfigured when the model has no rate', () => {
  renderCatalogDetails(
    {
      ...model,
      billing_mode: undefined,
      billing_expr: undefined,
      billing_usage_schema: undefined,
      model_price_unset: true,
      model_ratio: 37.5,
      enable_groups: ['default', 'vip'],
      group_model_prices: [
        { model: model.model_name, group: 'vip', unit: 'request', price: 0 },
      ],
    },
    { default: 1, vip: 2 }
  )
  expect(screen.getByText('vip')).toBeVisible()
  expect(screen.getByText(/\$0.*Per request/)).toBeVisible()
  expect(screen.getByRole('row', { name: /default/ })).toHaveTextContent(
    'Not configured'
  )
  expect(screen.queryByText(/\$75/)).not.toBeInTheDocument()
})

it('shows nested task conditions and prices in detail and group tables without ambiguous log matches', () => {
  vi.spyOn(api, 'get').mockResolvedValue({ data: { data: { groups: [] } } })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  const nestedModel: PricingModel = {
    ...model,
    billing_expr:
      'tier("standard", u("seconds") * (hour("Asia/Shanghai") >= 18 && hour("Asia/Shanghai") < 22 ? (u("resolution") == "4K" ? 0.12 : 0.072) : (u("resolution") == "4K" ? 0.15 : 0.09)))',
    billing_usage_schema: {
      seconds: { type: 'number', unit: 'second' },
      resolution: { enum: ['768P', '4K'] },
    },
  }
  render(
    <QueryClientProvider client={client}>
      <ModelCard model={nestedModel} onClick={vi.fn()} />
      <ModelPriceCell model={nestedModel} />
      <ModelDetailsContent
        model={nestedModel}
        groupRatio={{ default: 2 }}
        usableGroup={{ default: { desc: '', ratio: 2 } }}
        endpointMap={{}}
        priceRate={1}
        usdExchangeRate={1}
        tokenUnit='M'
      />
      <DynamicPricingBreakdown
        billingExpr={nestedModel.billing_expr}
        usageSchema={nestedModel.billing_usage_schema}
        matchedTierLabel='standard'
        usageFacts={{ seconds: 10, resolution: '4K' }}
      />
    </QueryClientProvider>
  )
  expect(
    screen.queryByText('Special billing expression')
  ).not.toBeInTheDocument()
  expect(
    screen.getAllByText(/resolution: 4K · 18:00–22:00 \(Asia\/Shanghai\)/)
      .length
  ).toBeGreaterThan(0)
  expect(
    screen.getAllByText(/resolution: 768P · Outside these times:/).length
  ).toBeGreaterThan(0)
  expect(screen.getByText('$0.072 – $0.15')).toBeVisible()
  expect(screen.getAllByText('$0.24').length).toBeGreaterThan(0)
  expect(screen.queryByText('Matched')).not.toBeInTheDocument()
})

it('explains missing task metadata while retaining the original expression', () => {
  const expression = 'tier("base", u("seconds") * 0.09)'
  render(<DynamicPricingBreakdown billingExpr={expression} />)
  expect(
    screen.getByText(
      'Task usage metadata is unavailable. Pricing details cannot be displayed.'
    )
  ).toBeVisible()
  expect(screen.getByText(expression)).toBeVisible()
})

it('falls back for omitted count labels and preserves canonical units for other quantities', () => {
  expect(taskUsageUnitLabel({ unit: 'count' }, 'zhCN', '次')).toBe('次')
  expect(
    taskUsageUnitLabel(
      { unit: 'token', unitLabel: { en: 'image' } },
      'en',
      '1M token'
    )
  ).toBe('1M token')
})

const imageModel: PricingModel = {
  ...model,
  model_name: 'image-model',
  billing_expr: 'tier("images", u("image_count") * 0.2)',
  billing_usage_schema: {
    image_count: {
      type: 'number',
      unit: 'count',
      unitLabel: { en: 'image', zh: '张', 'zh-TW': '張' },
      description: { en: 'Image generation unit price', zh: '图片生成单价' },
    },
  },
}

it.each([false, true])(
  'shows localized image labels and units only once in group pricing when configured=%s',
  async (configured) => {
    renderCatalogDetails({
      ...imageModel,
      billing_expr: configured ? imageModel.billing_expr : undefined,
    })
    await act(() => i18next.changeLanguage('zhCN'))
    expect(screen.queryByText('image_count')).not.toBeInTheDocument()
    if (configured) {
      expect(screen.getByText('图片生成单价')).toBeVisible()
      expect(screen.getByText('/ 张')).toBeVisible()
      expect(screen.queryByText('$0.2')).not.toBeInTheDocument()
      expect(screen.getByText('$0.4')).toBeVisible()
    } else {
      expect(screen.getByText('Not configured')).toBeVisible()
      expect(screen.queryByText(/\$/)).not.toBeInTheDocument()
    }
  }
)

it('updates count unit labels across cards, table cells and breakdowns with locale fallback', async () => {
  render(
    <>
      <div data-testid='card'>
        <ModelCard model={imageModel} onClick={() => {}} />
      </div>
      <div data-testid='cell'>
        <ModelPriceCell model={imageModel} />
      </div>
      <div data-testid='breakdown'>
        <DynamicPricingBreakdown
          billingExpr={imageModel.billing_expr}
          usageSchema={imageModel.billing_usage_schema}
        />
      </div>
    </>
  )
  for (const [language, unit] of [
    ['en', 'image'],
    ['zhTW', '張'],
    ['zhCN', '张'],
    ['fr', 'image'],
  ]) {
    await act(() => i18next.changeLanguage(language))
    for (const surface of ['card', 'cell', 'breakdown']) {
      expect(screen.getByTestId(surface)).toHaveTextContent(
        new RegExp(`/\\s*${unit}`)
      )
    }
  }
})

afterEach(async () => {
  cleanup()
  clients.forEach((client) => client.clear())
  clients.length = 0
  vi.restoreAllMocks()
  await i18next.changeLanguage('en')
})

it('refreshes memoized provider prices when the group or display currency changes', () => {
  const previous = useSystemConfigStore.getState().config.currency
  useSystemConfigStore
    .getState()
    .setConfig({ currency: DEFAULT_CURRENCY_CONFIG })
  try {
    const shared = {
      ...model,
      enable_groups: ['default', 'premium'],
      group_ratio: { default: 1, premium: 3 },
      billing_plugin_variants: [
        {
          plugin_key: 'alpha',
          plugin_name: 'Alpha',
          billing_expr: model.billing_expr ?? '',
          billing_usage_schema: model.billing_usage_schema ?? {},
        },
      ],
    }
    const view = render(
      <ModelPriceCell model={shared} options={{ selectedGroup: 'default' }} />
    )
    expect(view.container).toHaveTextContent('0.22/unit')
    view.rerender(
      <ModelPriceCell model={shared} options={{ selectedGroup: 'premium' }} />
    )
    expect(view.container).toHaveTextContent('0.66/unit')
    act(() =>
      useSystemConfigStore.getState().setConfig({
        currency: {
          ...DEFAULT_CURRENCY_CONFIG,
          quotaDisplayType: 'CNY',
          usdExchangeRate: 2,
        },
      })
    )
    expect(view.container).toHaveTextContent('1.32/unit')
  } finally {
    act(() => useSystemConfigStore.getState().setConfig({ currency: previous }))
  }
})

it('shows the localized group price without a duplicate standard task price', async () => {
  renderCatalogDetails(model)
  expect(
    screen.getByText('Song generation unit price', { exact: false })
  ).toBeVisible()
  expect(screen.queryByText('Tiered price table')).not.toBeInTheDocument()
  expect(screen.queryByText('Dynamic Pricing')).not.toBeInTheDocument()
  expect(screen.queryByText('music')).not.toBeInTheDocument()
  expect(screen.queryByText('$0.22')).not.toBeInTheDocument()
  expect(screen.getByText('$0.44')).toBeVisible()
  await act(() => i18next.changeLanguage('zhCN'))
  expect(screen.getByText('生成歌曲单价', { exact: false })).toBeVisible()
  await act(() => i18next.changeLanguage('fr'))
  expect(
    screen.getByText('Song generation unit price', { exact: false })
  ).toBeVisible()
})

it('labels even a single task price on model cards', async () => {
  render(<ModelCard model={model} onClick={() => {}} />)
  expect(screen.getByText('Song generation unit price')).toBeVisible()
  await act(() => i18next.changeLanguage('zhCN'))
  expect(screen.getByText('生成歌曲单价')).toBeVisible()
})

it('preserves condition tables, boolean states and additional charges', () => {
  render(
    <DynamicPricingBreakdown
      billingExpr='u("audio") == true ? tier("audio", 1 + u("seconds") * 0.8) : tier("silent", u("seconds") * 0.4)'
      usageSchema={{
        seconds: {
          type: 'number',
          unit: 'second',
          description: { en: 'Video generation unit price' },
        },
        audio: {
          type: 'boolean',
          description: { en: 'Whether audio is generated' },
        },
      }}
    />
  )
  expect(
    screen.getByRole('columnheader', { name: 'Applicable conditions' })
  ).toBeVisible()
  expect(screen.queryByText('Pricing conditions')).not.toBeInTheDocument()
  expect(
    screen.getAllByText('Whether audio is generated: Yes').length
  ).toBeGreaterThan(0)
  expect(
    screen.getAllByText('Whether audio is generated: No').length
  ).toBeGreaterThan(0)
  expect(screen.getAllByText('Additional charge').length).toBeGreaterThan(0)
  expect(screen.getAllByText('Video generation unit price')[0]).toHaveClass(
    'whitespace-normal',
    'break-words'
  )
})

it('keeps rules and custom expressions out of the simple price layout', () => {
  expect(hasSimpleTaskPricing(model)).toBe(true)
  expect(
    hasSimpleTaskPricing({
      ...model,
      billing_expr: `${model.billing_expr}|||when(header("x-fast") == "true") * 2`,
    })
  ).toBe(false)
  expect(
    hasSimpleTaskPricing({
      ...model,
      billing_expr: 'max(u("clips"), 2) * 0.22',
    })
  ).toBe(false)
  expect(taskPriceLabel(undefined, 'clips', 'fr')).toBe('clips')
  expect(
    taskPriceLabel({ en: 'Song price', zh: '歌曲单价' }, 'clips', 'zh-TW')
  ).toBe('歌曲单价')
  expect(
    taskPriceLabel({ en: 'Song price', zh: '歌曲单价' }, 'clips', 'ja')
  ).toBe('Song price')
})

const videoSchema: BillingUsageSchema = {
  tokens: {
    type: 'number',
    unit: 'token',
    description: { en: 'Billing token unit price', zh: '计费 Token 单价' },
  },
  resolution: {
    enum: ['480p', '720p', '1080p'],
    description: { en: 'Output resolution', zh: '输出分辨率' },
  },
  video_input: {
    enum: ['none', 'video'],
    description: { en: 'Reference video input', zh: '参考视频输入' },
    enumLabels: {
      none: { en: 'No reference video', zh: '无参考视频' },
      video: { en: 'With reference video', zh: '有参考视频' },
    },
  },
}
const videoExpression =
  'u("video_input") == "none" ? tier("none", u("tokens") * 10 / 1000000) : tier("video", u("tokens") * 6 / 1000000)'

it('uses plugin option labels and infers a unique fallback without expanding unrelated fields', async () => {
  render(
    <DynamicPricingBreakdown
      billingExpr={videoExpression}
      usageSchema={videoSchema}
    />
  )
  expect(screen.getAllByText('No reference video')).toHaveLength(2)
  expect(screen.getAllByText('With reference video')).toHaveLength(2)
  expect(screen.queryByText('Other cases')).not.toBeInTheDocument()
  expect(screen.queryByText('Pricing conditions')).not.toBeInTheDocument()
  expect(screen.queryByText('480p')).not.toBeInTheDocument()
  await act(() => i18next.changeLanguage('zhCN'))
  expect(screen.getAllByText('无参考视频')).toHaveLength(2)
  expect(screen.getAllByText('有参考视频')).toHaveLength(2)
  await act(() => i18next.changeLanguage('ja'))
  expect(screen.getAllByText('With reference video')).toHaveLength(2)
})

it('names ambiguous fallback rows other cases and keeps unmatched enum values readable', () => {
  const schema = {
    ...videoSchema,
    video_input: {
      ...videoSchema.video_input,
      enum: ['none', 'video', 'mixed'],
    },
  }
  render(
    <DynamicPricingBreakdown
      billingExpr={videoExpression}
      usageSchema={schema}
    />
  )
  expect(screen.getAllByText('Other cases')).toHaveLength(2)
  expect(taskEnumLabel(schema.video_input, 'mixed', 'zhCN')).toBe('mixed')
  expect(
    taskPricingConditions(
      [{ field: 'video_input', value: 'mixed' }],
      schema,
      'en',
      (key) => key
    )
  ).toBe('Reference video input: mixed')
  expect(
    taskEnumLabel(
      { enum: ['x'], enumLabels: { x: { en: 'English', zh: '中文' } } },
      'x',
      'fr'
    )
  ).toBe('English')
})

it('preserves all conditions and leaves multiple possible fallback combinations unspecified', () => {
  const tiers = getTaskPricingDisplayTiers(
    'u("resolution") == "720p" && u("video_input") == "none" ? tier("one", u("tokens") * 10 / 1000000) : tier("rest", u("tokens") * 6 / 1000000)',
    videoSchema
  )
  expect(
    taskPricingConditions(tiers[0].conditions, videoSchema, 'en', (key) => key)
  ).toBe('Output resolution: 720p · No reference video')
  expect(tiers[1].conditions).toEqual([])
})

it('uses the same recharge conversion and token unit in task condition prices', () => {
  render(
    <DynamicPricingBreakdown
      billingExpr={videoExpression}
      usageSchema={videoSchema}
      taskPriceOptions={{
        showRechargePrice: true,
        priceRate: 1,
        usdExchangeRate: 2,
      }}
    />
  )
  expect(screen.getAllByText('$5/1M token')).toHaveLength(2)
  expect(screen.getAllByText('$3/1M token')).toHaveLength(2)
})

it('shows only the public model rate and group multiplier in account pricing with legacy provider data', () => {
  const shared: PricingModel = {
    ...model,
    billing_plugin_variants: [
      {
        plugin_key: 'alpha',
        plugin_name: 'Private Alpha',
        billing_expr: 'tier("alpha", u("seconds") * 0.4)',
        billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
        billing_usage_examples: [
          { label: 'Alpha sample', facts: { seconds: 5 } },
        ],
      },
      {
        plugin_key: 'beta',
        plugin_name: 'Private Beta',
        billing_expr: 'tier("beta", u("credits") * 3)',
        billing_usage_schema: { credits: { type: 'number', unit: 'credit' } },
      },
    ],
  }
  render(
    <GroupPricingSection
      model={shared}
      groupRatio={{ default: 2 }}
      groups={['default']}
      priceRate={1}
      usdExchangeRate={1}
      tokenUnit='M'
    />
  )
  expect(
    screen.queryByRole('tablist', { name: 'Provider' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByText(/Private Alpha|Private Beta|Alpha sample|\$0\.8|\$6/)
  ).not.toBeInTheDocument()
  expect(screen.getByText('$0.44')).toBeVisible()
})

it('never fills missing public prices with channel prices in details, cards or table cells', () => {
  const shared: PricingModel = {
    ...model,
    billing_mode: undefined,
    billing_expr: undefined,
    billing_plugin_variants: [
      {
        plugin_key: 'alpha',
        plugin_name: 'Alpha',
        billing_expr: 'tier("alpha", u("seconds") * 0.4)',
        billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
      },
      {
        plugin_key: 'beta',
        plugin_name: 'Beta',
        billing_expr: 'tier("beta", u("seconds") * 0.8)',
        billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
      },
      {
        plugin_key: 'gamma',
        plugin_name: 'Gamma',
        billing_expr: '',
        billing_usage_schema: { credits: { type: 'number', unit: 'credit' } },
      },
    ],
  }
  renderCatalogDetails(shared)
  const client = new QueryClient()
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <ModelPriceCell model={shared} />
      <ModelCard model={shared} onClick={vi.fn()} />
    </QueryClientProvider>
  )
  expect(screen.getAllByText(/not configured/i)).toHaveLength(3)
  expect(
    screen.queryByText(/providers|0\.4|0\.8|1\.6/i)
  ).not.toBeInTheDocument()
})
