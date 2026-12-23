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
import { ModelExpressionEditor } from '@/features/system-settings/models/model-expression-editor'

import { useChannelCostSchema } from '../api'
import { channelCostEditorExpression } from '../lib/channel-cost-tiers'
import type { CostExpressionMode, ModelRoutingOverride } from '../types'

export default function CostExpressionDialog(props: {
  row: ModelRoutingOverride
  unit: string
  value: string
  onClose: () => void
  onApply: (mode: CostExpressionMode, value: string) => void
}) {
  const { t } = useTranslation()
  const editor = useRef<HTMLDivElement>(null)
  const [edited, setEdited] = useState<ReturnType<
    typeof splitBillingExprAndRequestRules
  > | null>(null)
  const query = useChannelCostSchema(props.row.channel_id, props.row.model)
  const schema = query.data
  const draft =
    edited ??
    splitBillingExprAndRequestRules(
      schema ? channelCostEditorExpression(props, schema) : ''
    )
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
      setEdited((current) => ({ ...(current ?? draft), billingExpr })),
    onRequestRuleExprChange: (requestRuleExpr: string) =>
      setEdited((current) => ({ ...(current ?? draft), requestRuleExpr })),
  }
  const usage: BillingUsageSchema = {}
  for (const [name, field] of Object.entries(schema?.usage_schema ?? {})) {
    usage[name] =
      field.type === 'boolean'
        ? {
            ...field,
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
          <ModelExpressionEditor
            {...editorProps}
            procurement
            modelName={props.row.model}
            usageSchema={schema.mode === 'task_expr' ? usage : undefined}
            usageExamples={examples}
          />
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
