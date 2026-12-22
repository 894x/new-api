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
import { useEffect, useEffectEvent, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { Link2Off } from '@/components/icons'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Skeleton } from '@/components/ui/skeleton'
import { routingPoolKeys } from '@/features/model-routing/api'
import { FormNavigationGuard } from '@/features/system-settings/components/form-navigation-guard'
import { toIntlLocale } from '@/i18n/languages'
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { formatNumber } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import {
  getGroupModelMatrix,
  groupModelMatrixKey,
  saveGroupModelMatrix,
  type GroupModelAccess,
} from '../group-model-api'
import { GroupModelTable } from './group-model-table'
import { MatrixPagination } from './matrix-pagination'

export function GroupModelWorkspace(props: {
  onDirtyChange: (dirty: boolean) => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const noChannelId = useId()
  const user = useAuthStore((state) => state.auth.user)
  const canRead =
    (user?.role ?? 0) >= ROLE.ADMIN &&
    hasPermission(
      user,
      ADMIN_PERMISSION_RESOURCES.CHANNEL,
      ADMIN_PERMISSION_ACTIONS.READ
    )
  const canWrite =
    canRead &&
    hasPermission(
      user,
      ADMIN_PERMISSION_RESOURCES.CHANNEL,
      ADMIN_PERMISSION_ACTIONS.WRITE
    )
  const client = useQueryClient()
  const [draft, setDraft] = useState<{
    config: GroupModelAccess
    revision: string
  } | null>(null)
  const [groupFilter, setGroupFilter] = useState('')
  const [modelFilter, setModelFilter] = useState('')
  const [channelId, setChannelId] = useState('')
  const [modelPage, setModelPage] = useState(1)
  const dirty = draft !== null
  const notifyDirty = useEffectEvent(props.onDirtyChange)
  useEffect(() => {
    notifyDirty(dirty)
  }, [dirty])
  useEffect(() => () => notifyDirty(false), [])
  const query = useQuery({
    queryKey: groupModelMatrixKey,
    queryFn: getGroupModelMatrix,
    enabled: canRead,
    refetchOnWindowFocus: false,
    meta: { errorToast: false },
  })
  const save = useMutation({
    mutationFn: () => {
      if (!draft) throw new Error('No pending matrix changes')
      return saveGroupModelMatrix(draft.config, draft.revision)
    },
    onSuccess: (result) => {
      client.setQueryData(groupModelMatrixKey, { ...query.data, ...result })
      setDraft(null)
      void client.invalidateQueries({ queryKey: routingPoolKeys.all })
      void client.invalidateQueries({ queryKey: ['model-routing-catalog'] })
      void client.invalidateQueries({ queryKey: ['user-routing-pools'] })
      toast.success(t('Saved successfully'))
    },
  })
  if (!canRead) {
    return <EmptyState title={t("You don't have necessary permission")} />
  }
  if (query.isPending) return <Skeleton className='min-h-32 flex-1' />
  if (query.isError) return <ErrorState onRetry={() => void query.refetch()} />
  const data = query.data
  const config = draft?.config ?? data.config
  const channels = data.channels ?? []
  const channel = channels.find((item) => String(item.id) === channelId)
  const groupOptions = channel?.groups ?? data.groups
  const modelOptions = channel?.models ?? data.models
  const groupTerm = groupFilter.trim().toLowerCase()
  const modelTerm = modelFilter.trim().toLowerCase()
  const groups = groupOptions.filter((group) =>
    group.toLowerCase().includes(groupTerm)
  )
  const models = modelOptions.filter((model) =>
    model.toLowerCase().includes(modelTerm)
  )
  const currentModelPage = Math.min(
    modelPage,
    Math.max(1, Math.ceil(models.length / 10))
  )
  return (
    <div className='flex min-h-0 min-w-0 flex-1 flex-col gap-3'>
      <FormNavigationGuard when={dirty} />
      <div className='flex flex-wrap items-center gap-2'>
        <div
          role='group'
          aria-label={t('Filters')}
          className='grid w-full min-w-0 grid-cols-1 gap-2 sm:max-w-3xl sm:grow sm:basis-[32rem] sm:grid-cols-3'
        >
          <Combobox
            allowCustomValue
            aria-label={t('Search groups')}
            placeholder={t('Search groups')}
            emptyText={t('No results found')}
            options={groupOptions.map((value) => ({ value, label: value }))}
            value={groupFilter}
            onValueChange={(value) => setGroupFilter(value ?? '')}
          />
          <Combobox
            allowCustomValue
            aria-label={t('Search models')}
            placeholder={t('Search models')}
            emptyText={t('No results found')}
            options={modelOptions.map((value) => ({ value, label: value }))}
            value={modelFilter}
            onValueChange={(value) => {
              setModelFilter(value ?? '')
              setModelPage(1)
            }}
          />
          <Combobox
            aria-label={t('Search channels')}
            placeholder={t('Channel name or ID')}
            options={[
              { value: '', label: t('All channels') },
              ...channels.map((item) => ({
                value: String(item.id),
                label: `${item.name} #${item.id}`,
              })),
            ]}
            value={channel ? channelId : ''}
            onValueChange={(value) => {
              setChannelId(value ?? '')
              setModelPage(1)
            }}
          />
        </div>
        {groups.length > 0 && models.length > 0 && (
          <span
            id={noChannelId}
            className='text-muted-foreground flex items-center gap-1.5 text-xs'
          >
            <Link2Off aria-hidden='true' className='size-3.5' />
            {t('No channel')}
          </span>
        )}
        <div className='ms-auto flex shrink-0 gap-2'>
          <Button
            variant='outline'
            disabled={save.isPending || (!dirty && query.isFetching)}
            onClick={() => {
              setDraft(null)
              void query.refetch()
            }}
          >
            {dirty ? t('Discard changes') : t('Refresh')}
          </Button>
          {canWrite && (
            <Button
              disabled={!dirty || save.isPending}
              onClick={() => save.mutate()}
            >
              {save.isPending ? t('Saving...') : t('Save')}
            </Button>
          )}
        </div>
      </div>
      {groups.length > 0 && models.length > 0 ? (
        <GroupModelTable
          data={data}
          noChannelId={noChannelId}
          groups={groups}
          models={models.slice(
            (currentModelPage - 1) * 10,
            currentModelPage * 10
          )}
          config={config}
          disabled={!canWrite || save.isPending}
          onChange={(group, selected) => {
            setDraft((previous) => {
              let next = { ...(previous?.config ?? data.config) }
              if (selected === null) delete next[group]
              else next = { ...next, [group]: selected }
              return {
                config: next,
                revision: previous?.revision ?? data.revision,
              }
            })
          }}
        />
      ) : (
        <EmptyState title={t('No Data')} />
      )}
      <div className='flex shrink-0 flex-wrap items-center justify-between gap-3'>
        <span className='text-muted-foreground text-xs'>
          {t('Groups')} · {formatNumber(groups.length, locale)}
        </span>
        <MatrixPagination
          axis='models'
          page={currentModelPage}
          pageSize={10}
          total={models.length}
          disabled={false}
          onPageChange={setModelPage}
        />
      </div>
    </div>
  )
}
