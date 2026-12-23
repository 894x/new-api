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
import type {
  BillingUsageExample,
  BillingUsageSchema,
} from '@/features/pricing/types'

import { TaskUsagePricingEditor } from './task-usage-pricing-editor'
import {
  TieredPricingEditor,
  type TieredPricingEditorProps,
} from './tiered-pricing-editor'

type ModelExpressionEditorProps = TieredPricingEditorProps & {
  usageSchema?: BillingUsageSchema
  usageExamples?: BillingUsageExample[]
  procurement?: boolean
}

// Each editor receives its own price. The schema describes the quantities
// available to that expression.
export function ModelExpressionEditor({
  usageSchema,
  usageExamples,
  procurement,
  modelName,
  ...editor
}: ModelExpressionEditorProps) {
  if (!usageSchema) {
    return <TieredPricingEditor {...editor} modelName={modelName} />
  }
  return (
    <TaskUsagePricingEditor
      {...editor}
      procurement={procurement}
      usageSchema={usageSchema}
      usageExamples={usageExamples}
    />
  )
}
