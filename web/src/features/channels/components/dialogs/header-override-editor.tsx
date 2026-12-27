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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Plus, Trash2, Search } from '@/components/icons'
import { JsonCodeEditor } from '@/components/json-code-editor'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { TableCell, TableRow } from '@/components/ui/table'
import { TabsContent } from '@/components/ui/tabs'

import { channelFormSchema } from '../../lib/channel-form'
import { headerMode, useHeaderModes } from '../parameter-view'
import { OperationBadge } from './param-override-editor-dialog'
import {
  ParameterEditor,
  ParameterPreview,
  ParameterTable,
  type ParameterNavigation,
  type ParameterField,
} from './parameter-editor'
import { PassthroughWarningDialog } from './passthrough-warning-dialog'

type HeaderField = 'header_override' | 'response_header_override'
type HeaderRow = { name: string; value: unknown }
type Props = {
  field: HeaderField
  navigation: ParameterNavigation
  value: string
  onSave: (text: string) => void
  onOpenChange: (open: boolean) => void
}

function headerRows(field: HeaderField, text: string): HeaderRow[] | null {
  if (!channelFormSchema.shape[field].safeParse(text).success) return null
  return Object.entries(JSON.parse(text.trim() || '{}')).map(
    ([name, value]) => ({ name, value })
  )
}

export function HeaderOverrideEditor(props: Props) {
  const { t } = useTranslation()
  const request = props.field === 'header_override'
  const [rows, setRows] = useState(() => headerRows(props.field, props.value))
  const [json, setJson] = useState(props.value)
  const pick = props.navigation.initialSelection
  const [index, setIndex] = useState(pick && 'index' in pick ? pick.index : 0)
  const [search, setSearch] = useState('')
  const [warning, setWarning] = useState<{
    next?: ParameterField
    text: string
  } | null>(null)
  const selected = rows?.[index]
  const title = request
    ? t('Request Header Override')
    : t('Response Header Override')
  const description = request
    ? t('Override request headers')
    : t(
        'Use a string to set a header, null to remove it, or from_body to read a field from a non-streaming JSON response. Global blocks take priority.'
      )
  const modes = useHeaderModes()
  const choices = request ? ['set', 'pass'] : ['set', 'remove', 'from_body']
  const mode = headerMode(selected?.value)
  // Keep duplicate names visible until validation instead of collapsing them into one entry.
  const entries = rows?.map((row) => [row.name, row.value] as const) ?? []
  let text = json
  if (rows) {
    text = entries.length
      ? JSON.stringify(Object.fromEntries(entries), null, 2)
      : ''
  }
  const validation = channelFormSchema.shape[props.field].safeParse(text)
  let error = ''
  if (!validation.success) error = t(validation.error.issues[0].message)
  if (rows && new Set(rows.map((row) => row.name)).size !== rows.length) {
    error = t('Duplicate header name')
  }
  function update(patch: Partial<HeaderRow>) {
    if (patch.name !== undefined) setSearch('')
    setRows(
      (current) =>
        current?.map((row, i) => (i === index ? { ...row, ...patch } : row)) ??
        null
    )
  }
  function apply(value: string, next?: ParameterField) {
    if (next) props.navigation.onSwitch(next, value)
    else props.onSave(value)
  }
  function submit(next?: ParameterField) {
    if (error) {
      toast.error(error)
      return
    }
    if (request) {
      const original = headerRows(props.field, props.value) ?? []
      const hasNewPassThrough = (headerRows(props.field, text) ?? []).some(
        ({ name }) =>
          /^(?:\*$|(?:re|regex):)/i.test(name.trim()) &&
          !original.some((old) => old.name === name)
      )
      if (hasNewPassThrough) {
        setWarning({ next, text })
        return
      }
    }
    apply(text, next)
  }
  const visible = rows
    ?.map((row, i) => ({ row, i }))
    .filter(({ row }) =>
      row.name.toLowerCase().includes(search.trim().toLowerCase())
    )
  return (
    <ParameterEditor
      open
      title={title}
      description={description}
      navigation={props.navigation}
      onOpenChange={props.onOpenChange}
      onSubmit={submit}
      mode={rows ? 'visual' : 'json'}
      onModeChange={(mode) => {
        if (mode === 'visual') {
          if (rows) return
          const parsed = headerRows(props.field, json)
          if (!parsed) {
            toast.error(error)
            return
          }
          setIndex(0)
          setSearch('')
          setRows(parsed)
          return
        }
        if (!rows) return
        if (rows.length !== new Set(rows.map((row) => row.name)).size) {
          toast.error(error)
          return
        }
        setJson(text)
        setRows(null)
      }}
      actions={
        <Button
          type='button'
          size='sm'
          variant='ghost'
          onClick={() => {
            setRows([])
            setIndex(0)
            setJson('')
            setSearch('')
          }}
        >
          {t('Reset')}
        </Button>
      }
      status={
        error ? (
          <span title={error} className='text-destructive'>
            {error}
          </span>
        ) : undefined
      }
    >
      <TabsContent value='json' className='flex min-h-0 flex-col'>
        <JsonCodeEditor
          ariaLabel={title}
          value={json}
          onChange={setJson}
          aria-invalid={!!error}
          className='m-3 flex min-h-0 flex-1 flex-col'
          heightClassName='min-h-0 flex-1'
        />
      </TabsContent>
      <TabsContent value='visual' className='flex min-h-0 flex-col'>
        {rows && (
          <div className='grid min-h-0 flex-1 grid-rows-[42%_1fr] md:grid-cols-[56%_44%] md:grid-rows-1'>
            <div className='flex min-h-0 min-w-0 flex-col border-r'>
              <div className='flex items-center gap-2 border-b px-3 py-2.5'>
                <Search className='text-muted-foreground size-4' />
                <Input
                  className='h-8 max-w-64 min-w-0'
                  value={search}
                  onChange={(event) => {
                    const keyword = event.target.value
                    setSearch(keyword)
                    setIndex(
                      rows.findIndex((row) =>
                        row.name
                          .toLowerCase()
                          .includes(keyword.trim().toLowerCase())
                      )
                    )
                  }}
                  aria-label={t('Search')}
                  placeholder={t('Search')}
                />
                <Button
                  type='button'
                  className='ml-auto'
                  onClick={() => {
                    setRows([...rows, { name: '', value: '' }])
                    setIndex(rows.length)
                    setSearch('')
                  }}
                >
                  <Plus />
                  {t('Add header')}
                </Button>
              </div>
              <ParameterTable
                label={title}
                columns={[
                  [t('Name'), 'w-[34%]'],
                  [t('Operation Type'), 'w-[29%]'],
                  [t('Value / Source'), ''],
                ]}
              >
                {visible?.map(({ row, i }) => (
                  <TableRow
                    key={i}
                    aria-selected={index === i}
                    onClick={() => setIndex(i)}
                  >
                    <TableCell>
                      <Button
                        type='button'
                        variant='ghost'
                        className='h-7 max-w-full justify-start px-1 font-mono'
                        onClick={() => setIndex(i)}
                      >
                        <span className='truncate'>
                          {row.name || t('Name')}
                        </span>
                      </Button>
                    </TableCell>
                    <TableCell>
                      <OperationBadge
                        mode={headerMode(row.value)}
                        label={modes[headerMode(row.value)]}
                      />
                    </TableCell>
                    <TableCell className='font-mono'>
                      {JSON.stringify(row.value)}
                    </TableCell>
                  </TableRow>
                ))}
              </ParameterTable>
              {!visible?.length && (
                <p className='text-muted-foreground p-3 text-center text-xs'>
                  {rows.length ? t('No matching rules') : t('No data')}
                </p>
              )}
            </div>
            <div className='bg-muted/15 min-h-0 min-w-0 space-y-3 overflow-auto border-t p-4 md:border-t-0'>
              <div className='flex items-center justify-between'>
                <h3 className='font-medium'>{title}</h3>
                {selected && (
                  <Button
                    type='button'
                    variant='ghost'
                    size='icon-sm'
                    aria-label={t('Delete')}
                    onClick={() => {
                      setRows(rows.filter((_, i) => i !== index))
                      setSearch('')
                      setIndex(Math.max(index - 1, 0))
                    }}
                  >
                    <Trash2 />
                  </Button>
                )}
              </div>
              {selected && (
                <>
                  <div className='grid grid-cols-2 gap-2'>
                    <div className='space-y-1'>
                      <Label htmlFor='header-name'>{t('Name')}</Label>
                      <Input
                        id='header-name'
                        value={selected.name}
                        className='font-mono'
                        onChange={(e) => update({ name: e.target.value })}
                        placeholder='X-Trace-Id'
                      />
                    </div>
                    <div className='space-y-1'>
                      <Label>{t('Operation Type')}</Label>
                      <Combobox
                        className='h-8'
                        aria-label={t('Operation Type')}
                        value={mode}
                        options={choices.map((value) => ({
                          value,
                          label: modes[value],
                        }))}
                        onValueChange={(value) => {
                          if (!value || value === mode) return
                          if (value === 'pass') {
                            update({
                              name: /^(?:\*$|(?:re|regex):)/i.test(
                                selected.name
                              )
                                ? selected.name
                                : '*',
                              value: true,
                            })
                          }
                          if (value === 'set') {
                            const passName =
                              request &&
                              /^(?:\*$|(?:re|regex):)/i.test(
                                selected.name.trim()
                              )
                            update({
                              name: passName ? '' : selected.name,
                              value: '',
                            })
                          }
                          if (value === 'remove') update({ value: null })
                          if (value === 'from_body') {
                            update({ value: { from_body: '' } })
                          }
                        }}
                      />
                    </div>
                  </div>
                  {(mode === 'set' || mode === 'from_body') && (
                    <div className='space-y-1'>
                      <Label htmlFor='header-value'>
                        {mode === 'set' ? t('Value') : t('Field Path')}
                      </Label>
                      <Input
                        id='header-value'
                        className='font-mono'
                        value={
                          mode === 'set'
                            ? String(selected.value)
                            : (selected.value as { from_body: string })
                                .from_body
                        }
                        onChange={(event) =>
                          update({
                            value:
                              mode === 'set'
                                ? event.target.value
                                : { from_body: event.target.value },
                          })
                        }
                      />
                    </div>
                  )}
                </>
              )}
              <p className='text-muted-foreground text-xs'>{description}</p>
              {request && (
                <p className='text-muted-foreground text-xs'>
                  {t('Supported variables')} ·{' '}
                  <code>{'{api_key} · {client_header:NAME}'}</code>
                </p>
              )}
              {error && <p className='text-destructive text-xs'>{error}</p>}
              {selected && (
                <ParameterPreview
                  key={index}
                  value={JSON.stringify(
                    { [selected.name]: selected.value },
                    null,
                    2
                  )}
                />
              )}
            </div>
          </div>
        )}
      </TabsContent>
      <PassthroughWarningDialog
        open={!!warning}
        kind='headers'
        onOpenChange={(open) => {
          if (!open) setWarning(null)
        }}
        handleConfirm={() => {
          if (warning) apply(warning.text, warning.next)
          setWarning(null)
        }}
      />
    </ParameterEditor>
  )
}
