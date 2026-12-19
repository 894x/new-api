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
import { useQuery } from '@tanstack/react-query'
import { useState, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import {
  combineBillingExpr,
  splitBillingExprAndRequestRules,
} from '@/features/pricing/lib/billing-expr'
import { compileBillingExpression } from '@/features/pricing/lib/billing-expression/parser'
import type { BillingUsageSchema } from '@/features/pricing/types'
import { TaskUsagePricingEditor } from '@/features/system-settings/models/task-usage-pricing-editor'
import { TieredPricingEditor } from '@/features/system-settings/models/tiered-pricing-editor'

import { getChannelCostSchema } from '../api'
import type { CostExpressionMode, ModelRoutingOverride } from '../types'

export default function CostExpressionDialog(props: {
  row: ModelRoutingOverride
  value: string
  onClose: () => void
  onApply: (mode: CostExpressionMode, value: string) => void
}) {
  const { t } = useTranslation()
  const editor = useRef<HTMLDivElement>(null)
  const [draft, setDraft] = useState(() =>
    splitBillingExprAndRequestRules(props.value)
  )
  const query = useQuery({
    queryKey: [
      'channels',
      'cost-schema',
      props.row.channel_id,
      props.row.model,
    ],
    queryFn: () => getChannelCostSchema(props.row.channel_id, props.row.model),
    retry: false,
    meta: { errorToast: false },
  })
  const schema = query.data
  const expression = combineBillingExpr(
    draft.billingExpr,
    draft.requestRuleExpr
  )
  const invalid =
    expression !== '' &&
    compileBillingExpression(expression).status === 'invalid'
  const editorProps = {
    ...draft,
    onBillingExprChange: (billingExpr: string) =>
      setDraft((current) => ({ ...current, billingExpr })),
    onRequestRuleExprChange: (requestRuleExpr: string) =>
      setDraft((current) => ({ ...current, requestRuleExpr })),
  }
  const usage: BillingUsageSchema = {}
  for (const [name, field] of Object.entries(schema?.usage_schema ?? {})) {
    // The shared matrix uses string selection keys. Keep the boolean type
    // so generated expressions and the request simulator use true/false.
    usage[name] =
      field.type === 'boolean'
        ? {
            ...field,
            enum: ['false', 'true'],
            enumLabels: { false: t('No'), true: t('Yes') },
          }
        : field
  }
  const examples = schema?.usage_examples?.map((example) => ({
    ...example,
    facts: Object.fromEntries(
      Object.entries(example.facts).map(([name, value]) => [
        name,
        usage[name]?.type === 'boolean' ? String(value) : value,
      ])
    ),
  }))
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      title={t('Upstream cost expression')}
      description={`${props.row.channel_name} · ${props.row.model}`}
      contentClassName='max-h-[90dvh] sm:max-w-5xl'
      footer={
        <>
          <Button type='button' variant='outline' onClick={props.onClose}>
            {t('Cancel')}
          </Button>
          <Button
            type='button'
            disabled={!schema || !expression || invalid || query.isError}
            onClick={() => {
              if (
                editor.current?.querySelector('[data-billing-invalid="true"]')
              ) {
                return
              }
              if (schema) props.onApply(schema.mode, expression)
            }}
          >
            {t('Apply')}
          </Button>
        </>
      }
    >
      {query.isPending && <p role='status'>{t('Loading...')}</p>}
      {query.isError && (
        <div role='alert'>
          {t('Failed to load model pricing')}{' '}
          <Button
            type='button'
            variant='outline'
            onClick={() => void query.refetch()}
          >
            {t('Retry')}
          </Button>
        </div>
      )}
      {schema && (
        <div ref={editor} className='space-y-3'>
          <p className='text-muted-foreground text-sm'>
            {t(
              'This expression calculates the channel cost in USD. It does not change customer charges. Apply the draft, then save the channel settings.'
            )}
          </p>
          {schema.mode === 'task_expr' ? (
            <TaskUsagePricingEditor
              {...editorProps}
              procurement
              usageSchema={usage}
              usageExamples={examples}
            />
          ) : (
            <TieredPricingEditor {...editorProps} modelName={props.row.model} />
          )}
          {invalid && (
            <p role='alert' className='text-destructive text-sm'>
              {t('Invalid expression syntax')}
            </p>
          )}
        </div>
      )}
    </Dialog>
  )
}
