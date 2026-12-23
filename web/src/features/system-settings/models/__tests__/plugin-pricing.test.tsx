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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createRef } from 'react'
import { afterEach, expect, it, vi } from 'vitest'

import { pricingFromDraft } from '@/features/model-pricing/pricing'
import type { BillingUsageSchema } from '@/features/pricing/types'
import { api } from '@/lib/api'
import { usePricingPreferencesStore } from '@/stores/pricing-preferences-store'

import {
  ModelPricingEditorPanel,
  type ModelPricingEditorPanelHandle,
  type ModelRatioData,
} from '../model-pricing-sheet'

let client: QueryClient | undefined

afterEach(() => {
  client?.clear()
  localStorage.clear()
  vi.restoreAllMocks()
})

function renderEditor(
  editData: ModelRatioData,
  usageSchema: BillingUsageSchema,
  dirty = vi.fn()
) {
  usePricingPreferencesStore.setState({ currency: 'USD' })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [], vendors: [] },
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { effective: {} } },
  })
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const ref = createRef<ModelPricingEditorPanelHandle>()
  render(
    <QueryClientProvider client={client}>
      <ModelPricingEditorPanel
        ref={ref}
        embedded
        editData={editData}
        usageSchema={usageSchema}
        onDirtyChange={dirty}
      />
    </QueryClientProvider>
  )
  return { ref, dirty }
}

const video: BillingUsageSchema = {
  seconds: { type: 'number', unit: 'second' },
}

it('edits one public model expression using usage metadata without any provider tabs or switches', async () => {
  const { ref } = renderEditor(
    { name: 'shared', billingMode: 'per-token' },
    video
  )
  await waitFor(() =>
    expect(screen.getByRole('tab', { name: 'Expression' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
  )
  expect(screen.queryByRole('tab', { name: 'Ordinary OpenAI' })).toBeNull()
  expect(screen.queryByRole('switch', { name: 'Upstream cost' })).toBeNull()
  const user = userEvent.setup()
  const price = screen.getByRole('textbox', { name: 'seconds' })
  await user.clear(price)
  await user.type(price, '0.15')
  const draft = await ref.current?.commitDraft()
  if (!draft) throw new Error('Missing pricing draft')
  expect(pricingFromDraft(draft)).toEqual({
    'billing_setting.billing_mode': 'tiered_expr',
    'billing_setting.billing_expr': 'tier("base", u("seconds") * 0.15)',
  })
})

it.each([
  ['token', 'tier("base", p * 2 + c * 4)', 'Input price', '2'],
  [
    'per-image',
    'tier("image", fixed(0.04)) * image_count',
    'Price per image',
    '0.04',
  ],
  ['explicit zero', 'tier("free", fixed(0))', 'Price per request', '0'],
])(
  'keeps an existing %s expression independent of task metadata',
  async (_kind, expression, field, value) => {
    const { ref } = renderEditor(
      { name: 'shared', billingMode: 'tiered_expr', billingExpr: expression },
      video
    )
    expect(screen.getByRole('textbox', { name: field })).toHaveValue(value)
    expect(screen.queryByRole('textbox', { name: 'seconds' })).toBeNull()
    expect(await ref.current?.commitDraft()).toMatchObject({
      billingExpr: expression,
    })
  }
)

it('can still convert a task image price to a per-image model expression', async () => {
  const { ref } = renderEditor(
    {
      name: 'image-model',
      billingMode: 'tiered_expr',
      billingExpr: 'tier("base", u("image_count") * 0.04)',
    },
    { image_count: { type: 'number', unit: 'count' } }
  )
  const user = userEvent.setup()
  await user.click(
    screen.getByRole('button', { name: 'Switch to fixed or token pricing' })
  )
  const price = screen.getByRole('textbox', { name: 'Price per image' })
  await user.clear(price)
  await user.type(price, '0.02')
  expect(await ref.current?.commitDraft()).toMatchObject({
    billingExpr: 'tier("image", fixed(0.02)) * image_count',
  })
})
