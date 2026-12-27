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
import { useContext, type ReactNode } from 'react'
import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Code, Wand2 } from '@/components/icons'
import { JsonCodeEditor } from '@/components/json-code-editor'
import { Button } from '@/components/ui/button'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'

import type { ChannelFormValues } from '../lib/channel-form'
import type { ParameterPolicyScope } from '../types'
import type { ParameterField } from './dialogs/parameter-editor'
import { ParameterOverview } from './parameter-overview'
import { ParameterOverviewContext } from './parameter-view'

export function ParameterJsonField(props: {
  name: ParameterField
  label: string
  description: string
  template: object
  defaultLabel?: string
  policyScope?: ParameterPolicyScope
  draft?: { value: string; onChange: (text: string) => void; error?: string }
  disabled?: boolean
  onEdit?: () => void
  onFillTemplate?: () => void
  extraActions?: ReactNode
  children?: ReactNode
}) {
  const { t } = useTranslation()
  const form = useFormContext<Pick<ChannelFormValues, ParameterField>>()
  const view = useContext(ParameterOverviewContext)
  if (view && view.active !== props.name) return null
  const inspect = view?.inspect
  const template = JSON.stringify(props.template, null, 2)
  return (
    <FormField
      control={form.control}
      name={props.name}
      render={({ field: stored }) => {
        const field = props.draft ? { ...stored, ...props.draft } : stored
        const editor = (
          <FormControl>
            <JsonCodeEditor
              value={field.value ?? ''}
              onChange={field.onChange}
              ariaLabel={props.label}
              name={field.name}
              onBlur={field.onBlur}
              textareaRef={field.ref}
              disabled={props.disabled}
              placeholder={template}
              heightClassName={
                view ? 'h-[45dvh] min-h-56' : 'h-20 min-h-20 max-h-20'
              }
            />
          </FormControl>
        )
        return (
          <FormItem
            role='group'
            aria-label={props.label}
            className='min-w-0 gap-2 border-t pt-3'
          >
            <div className='flex min-w-0 flex-col gap-2 sm:flex-row sm:items-start sm:justify-between'>
              <div className='min-w-0 space-y-1'>
                <FormLabel>{props.label}</FormLabel>
                <FormDescription>{props.description}</FormDescription>
              </div>
              <div className='flex max-w-full flex-wrap items-center gap-1 sm:shrink-0 sm:justify-end'>
                {props.onEdit && (
                  <Button
                    type='button'
                    size='sm'
                    disabled={props.disabled}
                    onClick={props.onEdit}
                  >
                    <Wand2 data-icon='inline-start' />
                    {t('Visual edit')}
                  </Button>
                )}
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  disabled={props.disabled}
                  onClick={
                    props.onFillTemplate ?? (() => field.onChange(template))
                  }
                >
                  <Code data-icon='inline-start' />
                  {t('Fill Template')}
                </Button>
                {props.extraActions}
                <Button
                  type='button'
                  size='sm'
                  variant='ghost'
                  disabled={props.disabled}
                  onClick={() => field.onChange('')}
                >
                  {t('Clear')}
                </Button>
              </div>
            </div>
            {inspect ? (
              <ParameterOverview
                name={props.name}
                label={props.label}
                value={field.value ?? ''}
                defaultLabel={props.defaultLabel}
                policyScope={props.policyScope}
                onInspect={inspect}
                disabled={props.disabled}
              >
                {editor}
              </ParameterOverview>
            ) : (
              editor
            )}
            {props.children}
            {props.draft?.error ? (
              <p role='alert' className='text-destructive text-sm'>
                {props.draft.error}
              </p>
            ) : (
              <FormMessage />
            )}
          </FormItem>
        )
      }}
    />
  )
}
