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
import { EXCLUDED_GROUPS, FILTER_ALL, QUOTA_TYPE_VALUES } from '../constants'
import type { PricingModel } from '../types'

// ----------------------------------------------------------------------------
// Model Helper Utilities
// ----------------------------------------------------------------------------

/** Older catalog responses can include private provider-specific rates. */
export function catalogPricingModel(model: PricingModel): PricingModel {
  if (!model.billing_plugin_variants?.length) return model
  return {
    ...model,
    billing_plugin_variants: undefined,
    billing_usage_examples: undefined,
  }
}

export function isModelPriceUnset(model: PricingModel): boolean {
  if (model.model_price_unset) return true
  if (model.billing_mode === 'tiered_expr') return !model.billing_expr?.trim()
  return !Number.isFinite(
    isTokenBasedModel(model) ? model.model_ratio : model.model_price
  )
}

/**
 * Get available groups for a model
 */
export function getAvailableGroups(
  model: PricingModel,
  usableGroup: Record<string, { desc: string; ratio: number }>
): string[] {
  const modelEnableGroups = Array.isArray(model.enable_groups)
    ? model.enable_groups
    : []

  const allGroups = modelEnableGroups.includes(FILTER_ALL)
  return Object.keys(usableGroup)
    .filter((g) => !EXCLUDED_GROUPS.includes(g))
    .filter((g) => allGroups || modelEnableGroups.includes(g))
}

/** Split eligible Key groups before quoting. A direct rate replaces the
 * base model rate only in its own group, including when its price is zero. */
export function getGroupPricing(model: PricingModel, selectedGroup?: string) {
  const enabled = model.enable_groups ?? []
  const groups = (
    enabled.includes(FILTER_ALL)
      ? Object.keys(model.group_ratio ?? {})
      : enabled
  ).filter(
    (group) =>
      !EXCLUDED_GROUPS.includes(group) &&
      (!selectedGroup ||
        selectedGroup === FILTER_ALL ||
        group === selectedGroup)
  )
  const prices = (model.group_model_prices ?? []).filter((price) =>
    groups.includes(price.group)
  )
  const direct = new Set(prices.map((price) => price.group))
  return { prices, inherited: groups.filter((group) => !direct.has(group)) }
}

/**
 * Read a configured group ratio while preserving valid zero ratios.
 */
export function getConfiguredGroupRatio(
  groupRatio: Record<string, number>,
  group: string
): number {
  const ratio = groupRatio[group]
  return typeof ratio === 'number' && Number.isFinite(ratio) ? ratio : 1
}

/**
 * Resolve the group ratio used by model square summary prices.
 *
 * When no specific group is selected, the model square shows the best price
 * available to the viewer. When a group filter is active, it shows that
 * group's price instead.
 */
export function getDisplayGroupRatio(
  model: PricingModel,
  selectedGroup?: string
): number {
  const modelEnableGroups = Array.isArray(model.enable_groups)
    ? model.enable_groups
    : []
  const groupRatio = model.group_ratio || {}

  if (
    selectedGroup &&
    selectedGroup !== FILTER_ALL &&
    modelEnableGroups.includes(selectedGroup)
  ) {
    return getConfiguredGroupRatio(groupRatio, selectedGroup)
  }

  if (modelEnableGroups.length === 0) {
    return 1
  }

  let minRatio = Number.POSITIVE_INFINITY

  for (const group of modelEnableGroups) {
    const ratio = groupRatio[group]
    if (
      typeof ratio === 'number' &&
      Number.isFinite(ratio) &&
      ratio < minRatio
    ) {
      minRatio = ratio
    }
  }

  return minRatio === Number.POSITIVE_INFINITY ? 1 : minRatio
}

/**
 * Replace model placeholder in endpoint path
 */
export function replaceModelInPath(path: string, modelName: string): string {
  return path.replaceAll('{model}', modelName)
}

/**
 * Check if model is token-based pricing
 */
export function isTokenBasedModel(model: PricingModel): boolean {
  return model.quota_type === QUOTA_TYPE_VALUES.TOKEN
}
