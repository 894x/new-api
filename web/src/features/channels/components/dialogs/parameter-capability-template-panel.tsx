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
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

import { getParameterCapabilityTemplates } from '../../api'
import {
  hasMediaCapability,
  stringifyParameterCapabilityConfig,
} from '../../lib/parameter-capabilities'
import {
  applyParameterCapabilityTemplate,
  rankParameterCapabilityTemplates,
  type TemplateContext,
} from '../../lib/parameter-capability-templates'
import type { ParameterCapabilityConfig } from '../../types'

type TemplatePanelProps = TemplateContext & {
  legacyChannel?: boolean
  config: ParameterCapabilityConfig
  onApply: (config: ParameterCapabilityConfig) => void
}

export function ParameterCapabilityTemplatePanel(props: TemplatePanelProps) {
  const { t } = useTranslation()
  const query = useQuery({
    queryKey: ['parameter-capability-templates'],
    queryFn: getParameterCapabilityTemplates,
    refetchOnWindowFocus: false,
    gcTime: 0,
    meta: { errorToast: false },
  })
  if (query.isPending) return <LoadingState />
  if (query.isError) {
    return (
      <ErrorState
        title={t('Failed to load')}
        onRetry={() => void query.refetch()}
      />
    )
  }
  const templates = rankParameterCapabilityTemplates(query.data, props)
  if (!templates.length) return <EmptyState title={t('No data available')} />
  return <TemplatePreview {...props} templates={templates} />
}

function TemplatePreview(
  props: TemplatePanelProps & {
    templates: ReturnType<typeof rankParameterCapabilityTemplates>
  }
) {
  const { t } = useTranslation()
  const [selected, setSelected] = useState(props.templates[0].id)
  const template =
    props.templates.find((item) => item.id === selected) ?? props.templates[0]
  const [alias, setAlias] = useState<string | null>(null)
  const model =
    template.id === selected ? (alias ?? template.model) : template.model
  const [replace, setReplace] = useState(false)
  const modelId = useId()
  const replaceId = useId()
  const preview = applyParameterCapabilityTemplate(
    props.config,
    template,
    model,
    replace,
    props.legacyChannel
  )
  return (
    <div className='flex h-full flex-col gap-3 overflow-auto p-5'>
      <div
        role='group'
        aria-label={t('Built-in templates')}
        className='flex shrink-0 flex-wrap items-center gap-3'
      >
        <Combobox
          aria-label={t('Built-in templates')}
          options={props.templates.map((item) => ({
            value: item.id,
            label: `${item.name} · ${item.sourceName}`,
            description: [item.model, item.pluginKey, item.version]
              .filter(Boolean)
              .join(' · '),
          }))}
          value={template.id}
          onValueChange={(id) => {
            if (!id || id === template.id) return
            setSelected(id)
            setAlias(null)
          }}
          className='h-8 w-full sm:w-64'
        />
        <div className='flex min-w-0 flex-1 basis-80 items-center gap-2'>
          <Label className='shrink-0' htmlFor={modelId}>
            {t('Upstream model name')}
          </Label>
          <Input
            id={modelId}
            className='min-w-0 flex-1'
            value={model}
            onChange={(event) => setAlias(event.target.value)}
          />
        </div>
        <div className='flex items-center gap-2'>
          <Checkbox
            id={replaceId}
            checked={replace}
            onCheckedChange={setReplace}
          />
          <Label htmlFor={replaceId}>
            {t('Replace existing constraints for template parameters')}
          </Label>
        </div>
        {template.documentation?.startsWith('https://') && (
          <a
            href={template.documentation}
            target='_blank'
            rel='noreferrer'
            className='text-primary text-xs underline'
          >
            {t('API Documentation')}
          </a>
        )}
        <Button
          className='ml-auto'
          type='button'
          disabled={!model.trim()}
          onClick={() => props.onApply(preview)}
        >
          {t('Apply template')}
        </Button>
      </div>
      {Object.entries(template.parameters).some(([path, parameter]) =>
        hasMediaCapability(path, parameter)
      ) && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Only image and video support is imported. Configure conversions in channel parameter overrides.'
          )}
        </p>
      )}
      <pre
        aria-label={t('Template configuration preview')}
        className='bg-muted min-h-32 flex-1 overflow-auto rounded-md p-3 text-xs'
      >
        {stringifyParameterCapabilityConfig(preview)}
      </pre>
    </div>
  )
}
