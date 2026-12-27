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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyButton } from '@/components/copy-button'
import {
  StaticDataTable,
  DataTableRowActionMenu,
} from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { Switch } from '@/components/ui/switch'

import { SettingsSection } from '../../components/settings-section'
import {
  listHooks,
  performHookAction,
  errorEvent,
  creditEvent,
  type Endpoint,
  type HookAction,
} from './api'
import { HookEditor } from './hook-editor'
import { HookHistory, DeliveryStatus } from './hook-history'

export function EventHooksSection() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const hooks = useQuery({
    queryKey: ['event-hooks', 'list'],
    queryFn: listHooks,
    refetchInterval: 30000,
  })
  const [editor, setEditor] = useState<Endpoint | 'new'>()
  const [secret, setSecret] = useState('')
  const [confirm, setConfirm] = useState<{
    action: HookAction
    title: string
    description: string
  }>()
  const mutation = useMutation({
    mutationFn: performHookAction,
    gcTime: 0,
    onSuccess: (value, action) => {
      setEditor(undefined)
      setConfirm(undefined)
      if (value) setSecret(value)
      else {
        toast.success(
          action.kind === 'test'
            ? t('Test successful')
            : t('Operation successful')
        )
      }
      void client.invalidateQueries({ queryKey: ['event-hooks'] })
    },
  })
  const busy = mutation.isPending
  const names = {
    [errorEvent]: t('Request error logged'),
    [creditEvent]: t('Online top-up succeeded'),
  }
  if (hooks.isLoading) return <LoadingState />
  if (!hooks.data) {
    return <ErrorState onRetry={() => void hooks.refetch()} />
  }
  return (
    <SettingsSection title={t('Event hooks')}>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Request errors are sent from memory. Only top-up notifications are saved for redelivery.'
          )}
        </p>
        <Button size='sm' disabled={busy} onClick={() => setEditor('new')}>
          {t('Add webhook')}
        </Button>
      </div>
      <StaticDataTable
        data={hooks.data}
        getRowKey={(ep) => ep.id}
        emptyContent={t('No webhooks yet')}
        columns={[
          {
            id: 'name',
            header: t('Webhook'),
            cellClassName: 'max-w-56',
            cell: (ep) => (
              <div>
                <div className='truncate font-medium'>{ep.name}</div>
                {ep.invalid_filters && (
                  <span className='text-destructive text-xs'>
                    {t('Repair filters')}
                  </span>
                )}
                <div className='text-muted-foreground truncate text-xs'>
                  {ep.host}
                </div>
              </div>
            ),
          },
          {
            id: 'events',
            header: t('Events'),
            cell: (ep) => (
              <div>
                {ep.errors && <div>{names[errorEvent]}</div>}
                {ep.topups && <div>{names[creditEvent]}</div>}
              </div>
            ),
          },
          {
            id: 'active',
            header: t('Enabled'),
            cell: (ep) => (
              <Switch
                checked={ep.enabled}
                disabled={busy || ep.invalid_filters}
                aria-label={`${t('Enabled')} ${ep.name}`}
                onCheckedChange={(enabled) =>
                  mutation.mutate({
                    kind: 'save',
                    id: ep.id,
                    input: {
                      name: ep.name,
                      url: '',
                      enabled,
                      errors: ep.errors,
                      topups: ep.topups,
                      version: ep.version,
                      filters: ep.filters,
                    },
                  })
                }
              />
            ),
          },
          {
            id: 'last',
            header: t('Last top-up delivery'),
            cell: (ep) => (ep.last ? <DeliveryStatus job={ep.last} /> : '—'),
          },
          {
            id: 'actions',
            header: t('Actions'),
            cell: (ep) => (
              <div className='flex items-center gap-1'>
                <Button
                  size='sm'
                  variant='outline'
                  disabled={busy}
                  onClick={() => setEditor(ep)}
                >
                  {t('Edit')}
                </Button>
                <DataTableRowActionMenu
                  ariaLabel={`${t('Open menu')} ${ep.name}`}
                >
                  {([errorEvent, creditEvent] as const)
                    .filter((type) =>
                      type === errorEvent ? ep.errors : ep.topups
                    )
                    .map((type) => (
                      <DropdownMenuItem
                        key={type}
                        disabled={busy}
                        onClick={() =>
                          mutation.mutate({ kind: 'test', id: ep.id, type })
                        }
                      >
                        {t('Test')} · {names[type]}
                      </DropdownMenuItem>
                    ))}
                  <DropdownMenuItem
                    disabled={busy}
                    onClick={() =>
                      setConfirm({
                        action: { kind: 'rotate', id: ep.id },
                        title: t('Rotate signing key'),
                        description: t(
                          'The previous key will stop working immediately.'
                        ),
                      })
                    }
                  >
                    {t('Rotate signing key')}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    disabled={busy}
                    variant='destructive'
                    onClick={() =>
                      setConfirm({
                        action: { kind: 'delete', id: ep.id },
                        title: `${t('Delete')} ${ep.name}`,
                        description: t('Pending deliveries will be cancelled.'),
                      })
                    }
                  >
                    {t('Delete')}
                  </DropdownMenuItem>
                </DataTableRowActionMenu>
              </div>
            ),
          },
        ]}
      />
      <HookHistory
        hooks={hooks.data}
        busy={busy}
        replay={(id) =>
          setConfirm({
            action: { kind: 'replay', id },
            title: t('Retry'),
            description: t('Resend this event with the same event ID?'),
          })
        }
      />
      {editor && (
        <HookEditor
          endpoint={editor === 'new' ? undefined : editor}
          busy={busy}
          save={(input) =>
            mutation.mutate({
              kind: 'save',
              id: editor === 'new' ? undefined : editor.id,
              input,
            })
          }
          close={() => setEditor(undefined)}
        />
      )}
      {confirm && (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) setConfirm(undefined)
          }}
          title={confirm.title}
          desc={confirm.description}
          destructive={confirm.action.kind !== 'replay'}
          isLoading={busy}
          handleConfirm={() => mutation.mutate(confirm.action)}
        />
      )}
      {secret && (
        <Dialog
          open
          title={t('Signing key')}
          description={t('Copy this key now. It will only be shown once.')}
          onOpenChange={(open) => {
            if (!open) {
              setSecret('')
              mutation.reset()
            }
          }}
        >
          <div className='flex items-center gap-2 rounded-md border p-3'>
            <code className='min-w-0 break-all'>{secret}</code>
            <CopyButton value={secret} />
          </div>
        </Dialog>
      )}
    </SettingsSection>
  )
}
