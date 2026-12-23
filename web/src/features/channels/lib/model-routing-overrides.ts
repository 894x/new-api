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
import type { TFunction } from 'i18next'

import {
  formatLocalCurrencyAmount,
  getBillingCurrencyDisplay,
} from '@/lib/currency'
import type { CurrencyConfig } from '@/stores/system-config-store'

import type {
  CostUnit,
  ModelRoutingOverride,
  ModelRoutingOverridePatch,
  ModelRoutingOverridesResponse,
} from '../types'

export const MAX_MODEL_CAPACITY = Number.MAX_SAFE_INTEGER

export const MAX_MODEL_ROUTING_WEIGHT = 2_147_483_637

export function normalizeUpstreamCostConversion(amount: number): number {
  // Snap away one rounding step of binary conversion noise when possible.
  const rounded = Number(amount.toPrecision(15))
  return Math.abs(amount - rounded) <= Math.abs(amount) * Number.EPSILON
    ? rounded
    : amount
}

export function upstreamCostPriceFromUSD(
  amountUSD: number,
  exchangeRate: number
): number {
  if (exchangeRate === 1) return amountUSD
  return normalizeUpstreamCostConversion(amountUSD * exchangeRate)
}

export function formatUpstreamCostPrice(
  amountUSD: number,
  locale: Intl.LocalesArgument,
  currency: CurrencyConfig
): string {
  const { exchangeRate } = getBillingCurrencyDisplay(currency)
  return formatLocalCurrencyAmount(
    upstreamCostPriceFromUSD(amountUSD, exchangeRate),
    { locale, maximumSignificantDigits: 17 },
    currency
  )
}

export type ModelRoutingOverrideDraft = Pick<
  Record<keyof ModelRoutingOverridePatch, string>,
  'priority_override' | 'weight_override'
> & {
  rpm_override?: string
  tpm_override?: string
  cost_discount_override?: string
  cost_unit_override?: string
}

export type ModelRoutingOverrideDraftField = keyof ModelRoutingOverrideDraft

export type ModelRoutingOverrideDraftState = {
  drafts: Record<string, ModelRoutingOverrideDraft>
  dirtyFields: ReadonlySet<string>
  serverDrafts: Record<string, ModelRoutingOverrideDraft>
}

export type ModelRoutingOverrideDraftError = {
  key: string
  field: keyof ModelRoutingOverrideDraft
}

export type ModelRoutingOverrideSerialization = {
  overrides: ModelRoutingOverridePatch[]
  errors: ModelRoutingOverrideDraftError[]
}

export function getModelRoutingOverrideKey(
  channelId: number,
  model: string
): string {
  return `${channelId}\u0000${model}`
}

export function getModelRoutingOverrideDirtyFieldKey(
  rowKey: string,
  field: ModelRoutingOverrideDraftField
): string {
  return `${rowKey}:${field}`
}

export function parseRoutingOverrideInput(
  rawValue: string
): number | null | undefined {
  const trimmedValue = rawValue.trim()
  if (trimmedValue === '') return null

  const parsedValue = Number(trimmedValue)
  if (!Number.isSafeInteger(parsedValue)) return undefined
  return parsedValue
}

export function createModelRoutingOverrideDrafts(
  rows: ModelRoutingOverride[]
): Record<string, ModelRoutingOverrideDraft> {
  return Object.fromEntries(
    rows.map((row) => [
      getModelRoutingOverrideKey(row.channel_id, row.model),
      {
        ...(row.cost_unit_override
          ? { cost_unit_override: row.cost_unit_override }
          : {}),
        ...(row.cost_discount_override !== undefined || row.cost_unit_override
          ? {
              cost_discount_override: String(
                row.cost_expression_override ??
                  row.cost_price_override ??
                  row.cost_discount_override ??
                  ''
              ),
            }
          : {}),
        ...(row.rpm_override !== undefined
          ? {
              rpm_override:
                row.rpm_override === null ? '' : String(row.rpm_override),
            }
          : {}),
        ...(row.tpm_override !== undefined
          ? {
              tpm_override:
                row.tpm_override === null ? '' : String(row.tpm_override),
            }
          : {}),
        priority_override:
          row.priority_override === null ? '' : String(row.priority_override),
        weight_override:
          row.weight_override === null ? '' : String(row.weight_override),
      },
    ])
  )
}

export function createModelRoutingOverrideDraftState(
  rows: ModelRoutingOverride[]
): ModelRoutingOverrideDraftState {
  const serverDrafts = createModelRoutingOverrideDrafts(rows)
  return {
    drafts: serverDrafts,
    dirtyFields: new Set(),
    serverDrafts,
  }
}

export function mergeModelRoutingOverrideDraftState(
  rows: ModelRoutingOverride[],
  currentState: ModelRoutingOverrideDraftState
): ModelRoutingOverrideDraftState {
  const serverDrafts = createModelRoutingOverrideDrafts(rows)
  const mergedDrafts: Record<string, ModelRoutingOverrideDraft> = {}
  const mergedDirtyFields = new Set<string>()

  for (const [key, serverDraft] of Object.entries(serverDrafts)) {
    const currentDraft = currentState.drafts[key]
    const mergedDraft = { ...serverDraft }

    for (const field of [
      'priority_override',
      'weight_override',
      'rpm_override',
      'tpm_override',
    ] as const) {
      const dirtyFieldKey = getModelRoutingOverrideDirtyFieldKey(key, field)
      if (
        !currentDraft ||
        !currentState.dirtyFields.has(dirtyFieldKey) ||
        currentDraft[field] === serverDraft[field]
      ) {
        continue
      }
      mergedDraft[field] = currentDraft[field] ?? ''
      mergedDirtyFields.add(dirtyFieldKey)
    }

    // Refresh the unit and amount as a pair. A background refetch must
    // never reinterpret an unsaved discount as a dollar price.
    const costFields = ['cost_unit_override', 'cost_discount_override'] as const
    if (
      currentDraft &&
      costFields.some((field) =>
        currentState.dirtyFields.has(
          getModelRoutingOverrideDirtyFieldKey(key, field)
        )
      )
    ) {
      for (const field of costFields) {
        if ((currentDraft[field] ?? '') === (serverDraft[field] ?? '')) continue
        mergedDraft[field] = currentDraft[field] ?? ''
        mergedDirtyFields.add(getModelRoutingOverrideDirtyFieldKey(key, field))
      }
    }
    mergedDrafts[key] = mergedDraft
  }

  return {
    drafts: mergedDrafts,
    dirtyFields: mergedDirtyFields,
    serverDrafts,
  }
}

export function updateModelRoutingOverrideDraftField(
  currentState: ModelRoutingOverrideDraftState,
  row: ModelRoutingOverride,
  field: ModelRoutingOverrideDraftField,
  value: string
): ModelRoutingOverrideDraftState {
  const key = getModelRoutingOverrideKey(row.channel_id, row.model)
  const serverDraft = currentState.serverDrafts[key]
  if (!serverDraft) return currentState

  const nextDrafts = {
    ...currentState.drafts,
    [key]: {
      ...(currentState.drafts[key] ?? serverDraft),
      [field]: value,
    },
  }
  const nextDirtyFields = new Set(currentState.dirtyFields)
  const dirtyFieldKey = getModelRoutingOverrideDirtyFieldKey(key, field)
  if (value === serverDraft[field]) {
    nextDirtyFields.delete(dirtyFieldKey)
  } else {
    nextDirtyFields.add(dirtyFieldKey)
  }

  return {
    drafts: nextDrafts,
    dirtyFields: nextDirtyFields,
    serverDrafts: currentState.serverDrafts,
  }
}

export function resetModelRoutingOverrideDraft(
  currentState: ModelRoutingOverrideDraftState,
  row: ModelRoutingOverride
): ModelRoutingOverrideDraftState {
  let state = currentState
  for (const field of [
    'priority_override',
    'weight_override',
    'rpm_override',
    'tpm_override',
    'cost_discount_override',
    'cost_unit_override',
  ] as const) {
    state = updateModelRoutingOverrideDraftField(state, row, field, '')
  }
  return state
}

export function ensureSuccessfulModelRoutingOverridesResponse(
  response: ModelRoutingOverridesResponse
): ModelRoutingOverridesResponse {
  if (!response.success) {
    throw new Error(
      response.message || 'Failed to load model routing overrides.'
    )
  }
  return response
}

export function collectChangedModelRoutingOverrides(
  rows: ModelRoutingOverride[],
  drafts: Record<string, ModelRoutingOverrideDraft>
): ModelRoutingOverrideSerialization {
  const changedOverrides: ModelRoutingOverridePatch[] = []
  const errors: ModelRoutingOverrideDraftError[] = []

  for (const row of rows) {
    const key = getModelRoutingOverrideKey(row.channel_id, row.model)
    const draft = drafts[key]
    if (!draft) continue
    const priorityOverride = parseRoutingOverrideInput(draft.priority_override)
    const weightOverride = parseRoutingOverrideInput(draft.weight_override)
    if (priorityOverride === undefined) {
      errors.push({ key, field: 'priority_override' })
    }
    if (
      weightOverride === undefined ||
      (weightOverride ?? 0) < 0 ||
      (weightOverride ?? 0) > MAX_MODEL_ROUTING_WEIGHT
    ) {
      errors.push({ key, field: 'weight_override' })
    }
    if (
      priorityOverride === undefined ||
      weightOverride === undefined ||
      (weightOverride ?? 0) < 0 ||
      (weightOverride ?? 0) > MAX_MODEL_ROUTING_WEIGHT
    ) {
      continue
    }
    const capacity: Pick<
      ModelRoutingOverridePatch,
      'rpm_override' | 'tpm_override'
    > = {}
    let invalidCapacity = false
    for (const field of ['rpm_override', 'tpm_override'] as const) {
      if (draft[field] === undefined && row[field] === undefined) continue
      const value = parseRoutingOverrideInput(draft[field] ?? '')
      if (
        value === undefined ||
        (value ?? 0) < 0 ||
        (value ?? 0) > MAX_MODEL_CAPACITY
      ) {
        errors.push({ key, field })
        invalidCapacity = true
      } else {
        capacity[field] = value
      }
    }
    if (invalidCapacity) {
      continue
    }
    const cost = parseCostOverride(
      draft.cost_unit_override ?? '',
      draft.cost_discount_override ?? '',
      row
    )
    if (!cost) {
      errors.push({ key, field: 'cost_discount_override' })
      continue
    }
    const sameRouting =
      priorityOverride === row.priority_override &&
      weightOverride === row.weight_override &&
      (capacity.rpm_override ?? null) === (row.rpm_override ?? null) &&
      (capacity.tpm_override ?? null) === (row.tpm_override ?? null)
    if (
      sameRouting &&
      (cost.cost_unit_override ?? null) === (row.cost_unit_override ?? null) &&
      (cost.cost_expression_override ?? null) ===
        (row.cost_expression_override ?? null) &&
      (cost.cost_price_override ?? null) ===
        (row.cost_price_override ?? null) &&
      (cost.cost_discount_override ?? null) ===
        (row.cost_discount_override ?? null)
    ) {
      continue
    }

    changedOverrides.push({
      ...(sameRouting ? { preserve_routing: true } : {}),
      ...capacity,
      ...cost,
      channel_id: row.channel_id,
      model: row.model,
      priority_override: priorityOverride,
      weight_override: weightOverride,
    })
  }

  return { overrides: changedOverrides, errors }
}

export function parseCostOverride(
  unit: string,
  raw: string,
  row: ModelRoutingOverride
):
  | Pick<
      ModelRoutingOverridePatch,
      | 'cost_discount_override'
      | 'cost_unit_override'
      | 'cost_price_override'
      | 'cost_expression_override'
    >
  | undefined {
  if (unit === 'task_expr' || unit === 'tiered_expr') {
    if (!raw.trim()) return undefined
    return {
      cost_unit_override: unit,
      cost_expression_override: raw.trim(),
      cost_price_override: null,
      cost_discount_override: null,
    }
  }
  if (unit === '') {
    const discount = parseCostDiscountInput(raw)
    if (discount === undefined) return undefined
    if (row.cost_unit_override) {
      return {
        cost_unit_override: null,
        cost_price_override: null,
        cost_discount_override: discount,
      }
    }
    if (discount == null && row.cost_discount_override === undefined) return {}
    return { cost_discount_override: discount }
  }
  if (unit !== 'per_image' && unit !== 'per_second' && unit !== 'per_request') {
    return undefined
  }
  const price = Number(raw)
  if (
    !raw.trim() ||
    !Number.isFinite(price) ||
    price < 0 ||
    price > Number.MAX_VALUE / 3600
  ) {
    return undefined
  }
  return {
    cost_unit_override: unit,
    cost_price_override: price,
    cost_discount_override: null,
  }
}

export function parseCostDiscountInput(
  rawValue: string
): number | null | undefined {
  if (rawValue.trim() === '') return null
  const value = Number(rawValue)
  if (!Number.isFinite(value) || value < 0 || value > 1) return undefined
  return value
}

export function costUnitLabel(unit: CostUnit, t: TFunction): string {
  if (unit === 'task_expr' || unit === 'tiered_expr') return t('Expression')
  if (unit === 'per_second') return t('Per Second')
  if (unit === 'per_request') return t('Per Request')
  return t('Per image')
}
