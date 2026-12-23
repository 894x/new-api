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
import { readTaskTierChain } from '@/features/pricing/lib/billing-expression/display'
import { compileBillingExpression } from '@/features/pricing/lib/billing-expression/parser'
import {
  generateTaskCondition,
  getTaskEnumFields,
  taskMatrixRowLabel,
} from '@/features/pricing/lib/task-expr'
import type {
  BillingUsageSchema,
  FixedModelPrice,
} from '@/features/pricing/types'

import type { ChannelCostSchema } from '../api'
import type { ModelRoutingOverride } from '../types'
import { parseCostOverride } from './model-routing-overrides'

const usageFields = { second: 'seconds', image: 'image_count' } as const

// A per-request task cost is already in USD. Only actual usage units
// introduce a multiplier. Blank combinations always reach the final base tier.
export function channelCostExpression(
  price: FixedModelPrice,
  schema: BillingUsageSchema,
  labels?: string[]
): string {
  const parts: string[] = []
  const usage =
    price.unit === 'request' ? '' : `u("${usageFields[price.unit]}") * `
  for (const [index, tier] of (price.tiers ?? []).entries()) {
    const conditions = Object.entries(tier.when).map(([field, value]) => ({
      field,
      value,
    }))
    const condition = generateTaskCondition(conditions, schema)
    const label = labels?.[index] ?? taskMatrixRowLabel(tier.when)
    parts.push(
      `${condition} ? tier(${JSON.stringify(label)}, ${usage}${tier.price})`
    )
  }
  parts.push(
    `tier(${JSON.stringify(labels?.at(-1) ?? 'base')}, ${usage}${price.price})`
  )
  return parts.join(' : ')
}

// Both entry points start with the channel’s current USD rule.
export function channelCostEditorExpression(
  {
    row,
    unit,
    value,
  }: { row: ModelRoutingOverride; unit: string; value: string },
  { mode, usage_schema: schema = {} }: ChannelCostSchema
): string {
  if (unit === 'task_expr' || unit === 'tiered_expr') return value
  if (!unit) return ''
  const price = parseCostOverride(unit, value, row)?.cost_price_override
  if (price == null) return ''
  if (mode === 'tiered_expr') {
    if (unit === 'per_request') return `tier("base", fixed(${price}))`
    if (unit === 'per_image') {
      return `tier("image", fixed(${price})) * image_count`
    }
    return ''
  }
  if (unit === 'per_request') {
    return channelCostExpression({ unit: 'request', price }, schema)
  }
  if (unit === 'per_second' && schema.seconds?.unit === 'second') {
    return channelCostExpression({ unit: 'second', price }, schema)
  }
  if (unit === 'per_image' && schema.image_count?.unit === 'count') {
    return channelCostExpression({ unit: 'image', price }, schema)
  }
  return ''
}

// Only edit single-unit rules that can be reproduced exactly. A hidden
// surcharge, request multiplier or provider-specific meter stays in the
// advanced editor, even if the display parser can summarize part of it.
export function readChannelCostTiers(
  expression: string,
  schema: BillingUsageSchema
): FixedModelPrice | null {
  const compiled = compileBillingExpression(expression)
  if (compiled.status !== 'ready') return null
  const tiers = readTaskTierChain(compiled.ast, schema, true, true)
  const fallback = tiers?.at(-1)
  if (!tiers || !fallback || fallback.conditions.length) return null

  let unit: FixedModelPrice['unit'] = 'request'
  if (
    Object.hasOwn(fallback.unitPrices, 'seconds') &&
    schema.seconds?.unit === 'second'
  ) {
    unit = 'second'
  } else if (
    Object.hasOwn(fallback.unitPrices, 'image_count') &&
    schema.image_count?.unit === 'count'
  ) {
    unit = 'image'
  } else if (Object.keys(fallback.unitPrices).length) return null

  const count = getTaskEnumFields(schema).length
  const rates: NonNullable<FixedModelPrice['tiers']> = []
  const price: FixedModelPrice = { unit, price: 0, tiers: rates }
  for (const tier of tiers) {
    const amount =
      unit === 'request' ? tier.constant : tier.unitPrices[usageFields[unit]]
    if (!Number.isFinite(amount) || amount < 0) return null
    if (tier === fallback) {
      price.price = amount
      continue
    }
    const when = Object.fromEntries(
      tier.conditions.map(({ field, value }) => [field, value])
    )
    if (Object.keys(when).length !== count) return null
    rates.push({ when, price: amount })
  }
  const source = channelCostExpression(
    price,
    schema,
    tiers.map((tier) => tier.label)
  )
  return source === expression.trim() ? price : null
}
