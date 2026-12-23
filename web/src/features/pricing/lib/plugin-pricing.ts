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
import type { BillingUsageSchema, PricingModel } from '../types'

// Only historical logs need the unit labels supplied by an older catalog.
// Neither the model price nor the log charge is computed here.
export function pluginUsageSchema(
  model: PricingModel | undefined,
  pluginKey: string | undefined
): BillingUsageSchema | undefined {
  const variant = model?.billing_plugin_variants?.find(
    (item) => item.plugin_key === pluginKey
  )
  return variant?.billing_usage_schema ?? model?.billing_usage_schema
}
