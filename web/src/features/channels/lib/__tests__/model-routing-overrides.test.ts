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
import { describe, expect, it } from 'vitest'

import { evaluateBillingExpression } from '@/features/pricing/lib/billing-expression/runtime'
import type {
  BillingUsageSchema,
  FixedModelPrice,
} from '@/features/pricing/types'

import type { ModelRoutingOverride } from '../../types'
import {
  channelCostEditorExpression,
  channelCostExpression,
  readChannelCostTiers,
} from '../channel-cost-tiers'
import {
  collectChangedModelRoutingOverrides,
  createModelRoutingOverrideDraftState,
  createModelRoutingOverrideDrafts,
  ensureSuccessfulModelRoutingOverridesResponse,
  getModelRoutingOverrideDirtyFieldKey,
  getModelRoutingOverrideKey,
  mergeModelRoutingOverrideDraftState,
  parseRoutingOverrideInput,
  parseCostDiscountInput,
  updateModelRoutingOverrideDraftField,
} from '../model-routing-overrides'

const row: ModelRoutingOverride = {
  channel_id: 7,
  channel_name: 'Primary channel',
  channel_type: 1,
  channel_status: 1,
  model: 'gpt-test',
  default_priority: 10,
  default_weight: 20,
  priority_override: null,
  weight_override: 3,
  effective_priority: 10,
  effective_weight: 3,
}

describe('channel cost tiers', () => {
  const schema: BillingUsageSchema = {
    seconds: { type: 'number', unit: 'second' },
    image_count: { type: 'number', unit: 'count' },
    audio: { type: 'boolean', enum: ['false', 'true'] },
    resolution: { enum: ['720P', '1080P'] },
  }

  it.each([
    ['tiered_expr', 'per_image', '0.04', 120000],
    ['tiered_expr', 'per_request', '0.04', 40000],
    ['task_expr', 'per_image', '0.04', 0.12],
    ['task_expr', 'per_request', '0.04', 0.04],
    ['task_expr', 'per_second', '0', 0],
  ] as const)(
    'preserves %s %s cost when opening a fixed price as an expression',
    (mode, unit, value, expected) => {
      const source = channelCostEditorExpression(
        { row, unit, value },
        { mode, usage_schema: schema }
      )
      const result = evaluateBillingExpression(source, {
        imageCount: 3,
        usage: { image_count: 3, seconds: 5 },
      })
      expect(result.status).toBe('success')
      if (result.status === 'success') {
        expect(result.cost).toBeCloseTo(expected, 12)
      }
    }
  )

  it('does not guess a price for an unavailable meter, a discount or an obsolete plugin price', () => {
    const mode = { mode: 'task_expr' } as const
    const channel = {
      ...row,
      plugin_costs: { first: 'tier("a", 1)' },
    }
    for (const [unit, value] of [
      ['per_second', '0.1'],
      ['', '0.6'],
      ['', ''],
    ]) {
      expect(
        channelCostEditorExpression({ row: channel, unit, value }, mode)
      ).toBe('')
    }
  })

  it.each([
    { unit: 'second', charged: 1.25, inherited: 0.5 },
    { unit: 'image', charged: 0.75, inherited: 0.3 },
    { unit: 'request', charged: 0.25, inherited: 0.1 },
  ] as const)(
    'round-trips per-$unit rates, free tiers and the unnamed fallback',
    ({ unit, charged, inherited }) => {
      const price: FixedModelPrice = {
        unit,
        price: 0.1,
        tiers: [
          { when: { audio: 'true', resolution: '1080P' }, price: 0.25 },
          { when: { audio: 'false', resolution: '720P' }, price: 0 },
        ],
      }
      const expression = channelCostExpression(price, schema)
      expect(readChannelCostTiers(expression, schema)).toEqual(price)
      for (const [audio, resolution, expected] of [
        [true, '1080P', charged],
        [false, '720P', 0],
        [false, '1080P', inherited],
      ] as const) {
        const result = evaluateBillingExpression(expression, {
          usage: { audio, resolution, seconds: 5, image_count: 3 },
        })
        expect(result.status).toBe('success')
        if (result.status === 'success') {
          expect(result.cost).toBeCloseTo(expected, 12)
        }
      }
    }
  )

  it.each([
    'tier("extra", 0.1 + u("seconds") * 0.02)',
    'tier("mixed", u("image_count") * 0.25 + u("seconds") * 0.1)',
    'tier("base", u("seconds") * 0.02) * (param("hd") == true ? 2 : 1)',
    'u("resolution") == "720P" ? tier("partial", u("seconds") * 0.1) : tier("base", u("seconds") * 0.2)',
    'tier("custom", u("other_meter") * 0.1)',
  ])('does not flatten advanced expression %s into simple tiers', (source) => {
    expect(readChannelCostTiers(source, schema)).toBeNull()
  })
})

describe('model routing override serialization', () => {
  it('preserves decimal cost discounts, explicit free cost and resets', () => {
    const costRow = { ...row, cost_discount_override: 0.3 }
    const key = getModelRoutingOverrideKey(row.channel_id, row.model)
    const drafts = createModelRoutingOverrideDrafts([costRow])
    for (const [input, expected] of [
      ['0.003125', 0.003125],
      ['0', 0],
      ['', null],
    ] as const) {
      drafts[key].cost_discount_override = input
      expect(
        collectChangedModelRoutingOverrides([costRow], drafts)
      ).toMatchObject({
        overrides: [{ cost_discount_override: expected }],
        errors: [],
      })
    }
    expect(parseCostDiscountInput('')).toBeNull()
    for (const input of ['-0.1', '1.01', 'Infinity', 'NaN', 'invalid']) {
      drafts[key].cost_discount_override = input
      expect(collectChangedModelRoutingOverrides([costRow], drafts)).toEqual({
        overrides: [],
        errors: [{ key, field: 'cost_discount_override' }],
      })
    }
  })

  it('preserves zero USD, rejects invalid prices and explicitly clears the previous unit', () => {
    const priced = {
      ...row,
      cost_unit_override: 'per_image' as const,
      cost_price_override: 2,
      cost_discount_override: null,
    }
    const drafts = createModelRoutingOverrideDrafts([priced])
    const key = getModelRoutingOverrideKey(row.channel_id, row.model)
    expect(
      collectChangedModelRoutingOverrides([priced], drafts).overrides
    ).toEqual([])
    for (const raw of ['', '-1', 'Infinity']) {
      drafts[key].cost_discount_override = raw
      expect(
        collectChangedModelRoutingOverrides([priced], drafts).errors
      ).toHaveLength(1)
    }
    drafts[key].cost_discount_override = '0'
    expect(
      collectChangedModelRoutingOverrides([priced], drafts).overrides[0]
    ).toMatchObject({
      cost_unit_override: 'per_image',
      cost_price_override: 0,
      cost_discount_override: null,
    })
    drafts[key].cost_unit_override = ''
    drafts[key].cost_discount_override = ''
    expect(
      collectChangedModelRoutingOverrides([priced], drafts).overrides[0]
    ).toMatchObject({
      cost_unit_override: null,
      cost_price_override: null,
      cost_discount_override: null,
    })
  })

  it('keeps a dirty cost discount when server data refreshes', () => {
    const costRow = { ...row, cost_discount_override: null }
    const key = getModelRoutingOverrideKey(row.channel_id, row.model)
    let state = createModelRoutingOverrideDraftState([costRow])
    state = updateModelRoutingOverrideDraftField(
      state,
      costRow,
      'cost_discount_override',
      '0.15'
    )
    state = mergeModelRoutingOverrideDraftState(
      [{ ...costRow, cost_discount_override: 0.2 }],
      state
    )
    expect(state.drafts[key].cost_discount_override).toBe('0.15')
  })
  it('distinguishes inherited, explicit zero, and non-zero values', () => {
    expect(parseRoutingOverrideInput('')).toBeNull()
    expect(parseRoutingOverrideInput('0')).toBe(0)
    expect(parseRoutingOverrideInput(' -4 ')).toBe(-4)
  })

  it('rejects non-integer input instead of converting it into inheritance', () => {
    expect(parseRoutingOverrideInput('1.5')).toBeUndefined()
    expect(parseRoutingOverrideInput('not-a-number')).toBeUndefined()
  })

  it('emits only changed pairs and preserves explicit zero and null resets', () => {
    const drafts = createModelRoutingOverrideDrafts([row])
    drafts[getModelRoutingOverrideKey(row.channel_id, row.model)] = {
      priority_override: '0',
      weight_override: '',
    }

    expect(collectChangedModelRoutingOverrides([row], drafts)).toEqual({
      overrides: [
        {
          channel_id: 7,
          model: 'gpt-test',
          priority_override: 0,
          weight_override: null,
        },
      ],
      errors: [],
    })
  })

  it('omits an unchanged pair from a patch', () => {
    const drafts = createModelRoutingOverrideDrafts([row])

    expect(collectChangedModelRoutingOverrides([row], drafts)).toEqual({
      overrides: [],
      errors: [],
    })
  })

  it('rejects a negative weight without serializing a partial patch', () => {
    const drafts = createModelRoutingOverrideDrafts([row])
    const key = getModelRoutingOverrideKey(row.channel_id, row.model)
    drafts[key] = {
      priority_override: '0',
      weight_override: '-1',
    }

    expect(collectChangedModelRoutingOverrides([row], drafts)).toEqual({
      overrides: [],
      errors: [{ key, field: 'weight_override' }],
    })
  })

  it('rejects a weight above the backend int32 limit', () => {
    const drafts = createModelRoutingOverrideDrafts([row])
    const key = getModelRoutingOverrideKey(row.channel_id, row.model)
    drafts[key] = {
      priority_override: '',
      weight_override: '2147483638',
    }

    expect(collectChangedModelRoutingOverrides([row], drafts)).toEqual({
      overrides: [],
      errors: [{ key, field: 'weight_override' }],
    })
  })

  it.each([
    {
      dirtyField: 'priority_override' as const,
      expectedDraft: { priority_override: '0', weight_override: '12' },
      expectedPatch: { priority_override: 0, weight_override: 12 },
    },
    {
      dirtyField: 'weight_override' as const,
      expectedDraft: { priority_override: '9', weight_override: '0' },
      expectedPatch: { priority_override: 9, weight_override: 0 },
    },
  ])(
    'keeps dirty $dirtyField while refreshing and patching the other field',
    ({ dirtyField, expectedDraft, expectedPatch }) => {
      const key = getModelRoutingOverrideKey(row.channel_id, row.model)
      let state = createModelRoutingOverrideDraftState([row])
      state = updateModelRoutingOverrideDraftField(state, row, dirtyField, '0')
      const refreshedRows = [
        { ...row, priority_override: 9, weight_override: 12 },
      ]

      state = mergeModelRoutingOverrideDraftState(refreshedRows, state)

      expect(state.drafts[key]).toEqual(expectedDraft)
      expect(state.dirtyFields).toEqual(
        new Set([getModelRoutingOverrideDirtyFieldKey(key, dirtyField)])
      )
      expect(
        collectChangedModelRoutingOverrides(refreshedRows, state.drafts)
      ).toEqual({
        overrides: [
          {
            channel_id: row.channel_id,
            model: row.model,
            ...expectedPatch,
          },
        ],
        errors: [],
      })
    }
  )

  it('clears field dirty state when the draft changes back to the server value', () => {
    const key = getModelRoutingOverrideKey(row.channel_id, row.model)
    let state = createModelRoutingOverrideDraftState([row])
    state = updateModelRoutingOverrideDraftField(
      state,
      row,
      'weight_override',
      '0'
    )
    expect(state.dirtyFields).toEqual(
      new Set([getModelRoutingOverrideDirtyFieldKey(key, 'weight_override')])
    )

    state = updateModelRoutingOverrideDraftField(
      state,
      row,
      'weight_override',
      '3'
    )

    expect(state.drafts[key]?.weight_override).toBe('3')
    expect(state.dirtyFields).toEqual(new Set())
  })

  it('compares later edits with the latest server value after a refetch', () => {
    const key = getModelRoutingOverrideKey(row.channel_id, row.model)
    let state = createModelRoutingOverrideDraftState([row])
    state = updateModelRoutingOverrideDraftField(
      state,
      row,
      'priority_override',
      '0'
    )
    state = mergeModelRoutingOverrideDraftState(
      [{ ...row, priority_override: 9 }],
      state
    )

    state = updateModelRoutingOverrideDraftField(
      state,
      row,
      'priority_override',
      '9'
    )

    expect(state.drafts[key]?.priority_override).toBe('9')
    expect(state.dirtyFields).toEqual(new Set())
  })

  it('throws when an HTTP 200 response reports a business failure', () => {
    expect(() =>
      ensureSuccessfulModelRoutingOverridesResponse({
        success: false,
        message: 'routing lookup failed',
      })
    ).toThrow('routing lookup failed')
  })
})
