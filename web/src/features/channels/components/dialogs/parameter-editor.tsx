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
import { useCallback, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { StaticDataTable } from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import {
  Braces,
  Settings2,
  FlaskConical,
  Table2,
  Layers,
  CheckCircle2,
  Maximize2,
  Minimize2,
  SlidersHorizontal,
} from '@/components/icons'
import { Button } from '@/components/ui/button'
import {
  TableBody,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { cn } from '@/lib/utils'

export type ParameterField =
  | 'param_override'
  | 'parameter_capabilities'
  | 'header_override'
  | 'response_header_override'
  | 'response_body_override'
export type ParameterSelection =
  | { index: number }
  | { path: string; ruleIndex?: number }
export type ParameterNavigation = {
  lockedFields?: ParameterField[]
  policyScope?: string
  initialSelection?: ParameterSelection
  active: ParameterField
  capabilityLabel: string
  full: boolean
  setFull: (full: boolean) => void
  onSwitch: (next: ParameterField, value: string) => void
}

export function ParameterFieldNav(props: {
  active: ParameterField
  capabilityLabel: string
  onChange: (field: ParameterField) => void
  lockedFields?: ParameterField[]
  errors?: Partial<Record<ParameterField, unknown>>
}) {
  const { t } = useTranslation()
  const revealActive = useCallback((node: HTMLButtonElement | null) => {
    node?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
  }, [])
  const labels: Record<ParameterField, string> = {
    parameter_capabilities: props.capabilityLabel,
    param_override: t('Request Body Override'),
    header_override: t('Request Header Override'),
    response_header_override: t('Response Header Override'),
    response_body_override: t('Response Body Override'),
  }
  return (
    <div
      className='flex min-w-0 flex-1 gap-1 overflow-x-auto'
      role='group'
      aria-label={t('Request and response overrides')}
    >
      {(Object.keys(labels) as ParameterField[]).map((field) => (
        <Button
          key={field}
          ref={field === props.active ? revealActive : undefined}
          type='button'
          variant='ghost'
          disabled={props.lockedFields?.includes(field)}
          aria-pressed={field === props.active}
          className={cn(
            'text-muted-foreground aria-pressed:border-b-primary aria-pressed:text-primary h-12 rounded-none border-b-2 px-2 text-[13px]',
            !!props.errors?.[field] &&
              'text-destructive aria-pressed:text-destructive aria-pressed:border-b-destructive'
          )}
          aria-invalid={!!props.errors?.[field]}
          onClick={() => {
            if (field !== props.active) {
              props.onChange(field)
            }
          }}
        >
          {labels[field]}
        </Button>
      ))}
    </div>
  )
}

export function ParameterEditor(props: {
  title: string
  heading?: string
  description: string
  children: ReactNode
  navigation?: ParameterNavigation
  onSubmit: (next?: ParameterField) => void
  onOpenChange: (open: boolean) => void
  open: boolean
  status?: ReactNode
  actions?: ReactNode
  mode: string
  onModeChange: (value: string) => void
  capabilityTabs?: 'basic' | 'extended'
  tools?: ReactNode
}) {
  const { t } = useTranslation()
  const full = props.navigation?.full ?? false
  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={props.title}
      description={props.description}
      headerClassName='sr-only'
      contentHeight='100%'
      contentClassName={cn(
        '[&>div:has(>div>[data-parameter-body])]:mx-0 flex h-[min(94dvh,50rem)] min-h-0 flex-col gap-0 overflow-hidden rounded-xl p-0 sm:max-w-[min(96vw,80rem)] sm:p-0',
        full &&
          'h-dvh max-h-[var(--dialog-available-height,100dvh)] max-w-full rounded-none sm:max-w-full'
      )}
      bodyClassName='flex h-full min-h-0 flex-col p-0'
      footerClassName='mx-0 mb-0 flex-row items-center justify-end gap-2 rounded-none border-t px-4 py-2.5 sm:mx-0 sm:mb-0 sm:px-4 sm:py-2.5'
      footer={
        <>
          <div
            className='mr-auto flex min-w-0 items-center gap-2 truncate text-xs'
            role='status'
          >
            {props.navigation?.policyScope &&
              (props.navigation.active === 'parameter_capabilities' ||
                props.navigation.active === 'param_override') && (
                <span className='text-primary'>{t('V2 draft')}</span>
              )}
            {props.status ?? (
              <span className='flex items-center gap-1 text-emerald-600 dark:text-emerald-400'>
                <CheckCircle2 className='size-4' />
                {t('Configuration valid')}
              </span>
            )}
          </div>
          {props.actions}
          <Button
            type='button'
            variant='outline'
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button type='button' onClick={() => props.onSubmit()}>
            {t('Save')}
          </Button>
        </>
      }
    >
      <Tabs
        value={props.mode}
        onValueChange={props.onModeChange}
        data-parameter-body=''
        className='h-full min-h-0 gap-0 overflow-hidden'
        onKeyDown={(event) => {
          if (
            (event.metaKey || event.ctrlKey) &&
            event.key.toLowerCase() === 's'
          ) {
            event.preventDefault()
            event.stopPropagation()
            props.onSubmit()
          }
        }}
      >
        <div className='flex shrink-0 flex-wrap items-center gap-x-2 border-b px-3 lg:flex-nowrap'>
          {props.navigation ? (
            <>
              <SlidersHorizontal className='bg-primary/10 text-primary hidden size-8 shrink-0 rounded-md p-1 sm:block' />
              <ParameterFieldNav
                lockedFields={props.navigation.lockedFields}
                active={props.navigation.active}
                capabilityLabel={props.navigation.capabilityLabel}
                onChange={props.onSubmit}
              />
            </>
          ) : (
            <div className='flex h-12 min-w-0 flex-1 items-center gap-2'>
              <SlidersHorizontal className='text-primary size-5' />
              <h2 className='shrink-0 text-sm font-semibold'>
                {props.heading ?? props.title}
              </h2>
              <span
                className='text-muted-foreground hidden truncate text-xs md:block'
                title={props.description}
              >
                {props.description}
              </span>
            </div>
          )}
          <div className='order-last flex w-full min-w-0 items-center gap-2 overflow-x-auto border-t py-1.5 lg:order-none lg:w-auto lg:max-w-[52%] lg:border-0'>
            <TabsList
              aria-label={t('Mode')}
              className='shrink-0 [&_button]:text-xs'
            >
              {props.capabilityTabs ? (
                <TabsTrigger value='capabilities'>
                  <Settings2 data-icon='inline-start' />
                  {t('Capabilities')}
                </TabsTrigger>
              ) : (
                <TabsTrigger value='visual'>
                  <Table2 data-icon='inline-start' />
                  {t('Visual')}
                </TabsTrigger>
              )}
              <TabsTrigger value='json'>
                <Braces data-icon='inline-start' />
                {t('JSON Editor')}
              </TabsTrigger>
              {props.capabilityTabs === 'extended' && (
                <>
                  <TabsTrigger value='validation'>
                    <FlaskConical data-icon='inline-start' />
                    {t('Request validation')}
                  </TabsTrigger>
                  <TabsTrigger value='templates'>
                    <Layers data-icon='inline-start' />
                    {t('Built-in templates')}
                  </TabsTrigger>
                </>
              )}
            </TabsList>
            {props.tools}
          </div>
          <div className='mr-8 flex shrink-0 items-center'>
            {props.navigation && (
              <Button
                variant='ghost'
                size='icon-sm'
                type='button'
                aria-label={full ? t('Exit fullscreen') : t('Fullscreen')}
                onClick={() => props.navigation?.setFull(!full)}
              >
                {full ? <Minimize2 /> : <Maximize2 />}
              </Button>
            )}
          </div>
        </div>
        {props.children}
      </Tabs>
    </Dialog>
  )
}

export function ParameterTable(props: {
  label: string
  columns: [string, string][]
  children: ReactNode
  overview?: boolean
}) {
  return (
    <StaticDataTable
      className={cn(
        'bg-transparent p-0 shadow-none sm:p-0',
        props.overview
          ? 'flex-none rounded-lg border [&_tbody_tr]:h-8! [&_tbody_tr:last-child_td]:border-b-0'
          : 'min-h-0 flex-1 rounded-none border-0 [&_[data-slot=table-container]]:h-full [&_[data-slot=table-container]]:overflow-auto'
      )}
      tableProps={{ compact: true, 'aria-label': props.label }}
      tableClassName={cn(
        'my-0 min-w-[30rem] table-fixed border-spacing-0 [&_th]:truncate [&_th]:px-2 [&_td]:truncate [&_td]:border-b [&_td]:px-2 [&_td]:text-xs [&_tr>*]:rounded-none! [&_tbody_tr]:cursor-pointer [&_tbody_tr]:focus-visible:outline-primary [&_tbody_tr]:focus-visible:outline-2 [&_tr[aria-selected=true]>td]:bg-primary/10! [&_tr[aria-selected=true]>td:first-child]:shadow-[inset_3px_0_var(--primary)]',
        !props.overview && '[&_thead]:sticky [&_thead]:top-0 [&_thead]:z-10'
      )}
    >
      <TableHeader>
        <TableRow>
          {props.columns.map(([title, width]) => (
            <TableHead key={title} className={width} title={title}>
              {title}
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>{props.children}</TableBody>
    </StaticDataTable>
  )
}

export function ParameterPreview(props: { value: string }) {
  const { t } = useTranslation()
  if (!props.value) return null
  return (
    <div className='min-w-0 border-t pt-2'>
      <div className='mb-1 flex items-center gap-1.5 text-xs font-medium'>
        <Braces className='text-muted-foreground size-4' />
        {t('JSON preview')}
        <CopyButton className='ml-auto size-7' value={props.value} />
      </div>
      <pre
        aria-label={t('JSON preview')}
        className='bg-background/70 text-foreground rounded-md border p-2 font-mono text-xs leading-5 wrap-anywhere whitespace-pre-wrap'
      >
        {props.value}
      </pre>
    </div>
  )
}
