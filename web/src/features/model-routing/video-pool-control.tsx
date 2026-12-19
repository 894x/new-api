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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useEffectEvent, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { handleServerError } from '@/lib/handle-server-error'

import { routingPoolKeys } from './api'
import {
  getVideoPools,
  restoreVideoPool,
  saveVideoPools,
  videoPoolSchema,
  type VideoScope,
  type VideoPoolData,
  type VideoValues,
} from './video-pool-api'
import { VideoPoolFields } from './video-pool-fields'
import { VideoPoolMonitor } from './video-pool-monitor'

interface VideoPoolProps {
  scope: VideoScope
  resolutions?: string[]
  canWrite: boolean
  disabled?: boolean
  monitorOnly?: boolean
}

export function VideoPoolControl(props: VideoPoolProps) {
  const { t } = useTranslation()
  const [resolution, setResolution] = useState('')
  const [dirty, setDirty] = useState(false)
  const [busy, setBusy] = useState(false)
  const [discard, setDiscard] = useState(false)
  const scope = props.scope
  const query = useQuery({
    queryKey: ['video-routing-pools', scope, resolution],
    queryFn: () => getVideoPools(scope, resolution),
    enabled: !!resolution,
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchInterval: props.monitorOnly && resolution ? 15000 : false,
    meta: { errorToast: false },
  })
  const data = query.data
  const label = (v: string) =>
    v === 'unspecified' ? t('Unspecified resolution') : v.toUpperCase()
  const close = () => {
    if (busy) return
    if (dirty) {
      setDiscard(true)
      return
    }
    setResolution('')
  }
  const tiers = [
    ...new Set([
      '480p',
      '720p',
      '1080p',
      '4k',
      ...(data?.pools.map((p) => p.resolution) ?? props.resolutions ?? []),
      resolution,
    ]),
  ].filter(Boolean)
  const otherTiers = data?.resolutions.filter((v) => !tiers.includes(v)) ?? []
  return (
    <>
      <div className='flex min-w-0 flex-wrap gap-1'>
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={props.disabled}
          onClick={() => setResolution(props.resolutions?.[0] ?? '720p')}
        >
          {props.monitorOnly
            ? t('Video routing metrics')
            : t('Resolution pools')}
        </Button>
        {!props.monitorOnly &&
          props.resolutions?.map((value) => (
            <Button
              key={value}
              type='button'
              variant='secondary'
              size='sm'
              disabled={props.disabled}
              onClick={() => setResolution(value)}
            >
              {label(value)}
            </Button>
          ))}
      </div>
      {resolution && (
        <Dialog
          open
          onOpenChange={(value) => {
            if (!value) close()
          }}
          title={
            props.monitorOnly
              ? t('Video routing metrics')
              : t('Resolution pools')
          }
          description={`${scope.model} · ${scope.routing_group} · ${label(resolution)}`}
          contentClassName='sm:max-w-5xl'
          bodyClassName='space-y-4'
        >
          <div
            role='group'
            aria-label={t('Resolution')}
            className='flex flex-wrap items-center gap-1.5'
          >
            {tiers.map((value) => (
              <Button
                type='button'
                key={value}
                size='sm'
                aria-pressed={resolution === value}
                disabled={busy || dirty}
                variant={resolution === value ? 'default' : 'outline'}
                onClick={() => setResolution(value)}
              >
                {label(value)}
              </Button>
            ))}
            {otherTiers.length > 0 && (
              <Combobox
                aria-label={t('More resolutions')}
                placeholder={t('More resolutions')}
                options={otherTiers.map((v) => ({ value: v, label: label(v) }))}
                value={null}
                disabled={busy || dirty}
                onValueChange={(value: string | null) => {
                  if (value) setResolution(value)
                }}
                className='min-w-40 sm:max-w-52'
              />
            )}
          </div>
          {query.isPending && <LoadingState />}
          {query.isError && (
            <ErrorState
              title={t('Failed to load or save video routing pools')}
              onRetry={() => void query.refetch()}
            />
          )}
          {data && (
            <>
              <VideoPoolMonitor
                data={data}
                refreshing={query.isFetching}
                refresh={() => void query.refetch()}
              />
              {!props.monitorOnly && (
                <VideoEditor
                  key={resolution}
                  scope={scope}
                  data={data}
                  resolution={resolution}
                  canWrite={props.canWrite && !query.isError}
                  setDirty={setDirty}
                  setBusy={setBusy}
                  close={() => setResolution('')}
                />
              )}
            </>
          )}
          <ConfirmDialog
            open={discard}
            onOpenChange={setDiscard}
            title={t('Discard changes?')}
            desc={t('Unsaved changes will be lost.')}
            confirmText={t('Discard')}
            destructive
            handleConfirm={() => {
              setDirty(false)
              setDiscard(false)
              setResolution('')
            }}
          />
        </Dialog>
      )}
    </>
  )
}

function VideoEditor(props: {
  scope: VideoScope
  data: VideoPoolData
  resolution: string
  canWrite: boolean
  setDirty: (value: boolean) => void
  setBusy: (value: boolean) => void
  close: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  // Freeze revisions for all copy targets until the editor is reopened. A
  // background preview refresh must not silently rebase an unsaved draft.
  const [initial] = useState(props.data)
  const [copies, setCopies] = useState<string[]>([])
  const [confirm, setConfirm] = useState<'restore' | 'save' | null>(null)
  const pool = initial.pools.find((v) => v.resolution === props.resolution)
  const form = useForm<VideoValues>({
    resolver: zodResolver(videoPoolSchema),
    defaultValues: videoPoolSchema.parse(
      pool ?? initial.effective_pool ?? initial.default_pool
    ),
  })
  const dirty = form.formState.isDirty || copies.length > 0
  const mutate = useMutation({
    mutationFn: async (action: 'restore' | VideoValues) => {
      if (!props.canWrite) {
        throw new Error(t('No permission to perform this action'))
      }
      if (action === 'restore') {
        if (!pool) throw new Error(t('Invalid video routing pool'))
        await restoreVideoPool(props.scope, props.resolution, pool.revision)
      } else {
        const rows = [props.resolution, ...copies].map((resolution) => ({
          ...action,
          resolution,
          revision:
            initial.pools.find((v) => v.resolution === resolution)?.revision ??
            '',
        }))
        await saveVideoPools(props.scope, rows)
      }
    },
    onMutate: () => props.setBusy(true),
    onSuccess: async () => {
      props.setDirty(false)
      props.setBusy(false)
      props.close()
      toast.success(t('Saved successfully'))
      await Promise.all(
        [
          ['video-routing-pools'],
          routingPoolKeys.all,
          ['user-routing-pools'],
          ['routing-monitor'],
          ['routing-monitor-pool'],
          ['routing-service-types'],
        ].map((queryKey) => client.invalidateQueries({ queryKey }))
      )
    },
    onError: (error) => handleServerError(error, t('Failed to save')),
    onSettled: () => {
      props.setBusy(false)
      setConfirm(null)
    },
  })
  const disabled = !props.canWrite || mutate.isPending
  const save = form.handleSubmit((values) => {
    if (copies.length || !values.channels.some((c) => c.enabled)) {
      setConfirm('save')
      return
    }
    mutate.mutate(values)
  })
  const notifyDirty = useEffectEvent(props.setDirty)
  useEffect(() => notifyDirty(dirty), [dirty])
  return (
    <>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <h3 className='text-sm font-medium'>{t('Scheduling settings')}</h3>
        <Badge variant='outline'>
          {pool ? t('Independent pool') : t('Inherited')}
        </Badge>
      </div>
      <VideoPoolFields
        form={form}
        data={initial}
        resolution={props.resolution}
        disabled={disabled}
        copies={copies}
        setCopies={setCopies}
      />
      <div className='bg-background sticky bottom-0 flex flex-wrap items-center justify-end gap-2 border-t py-3'>
        {pool && props.canWrite && (
          <Button
            type='button'
            variant='outline'
            className='sm:mr-auto'
            disabled={disabled}
            onClick={() => setConfirm('restore')}
          >
            {t('Restore inheritance')}
          </Button>
        )}
        <Button
          type='button'
          variant='ghost'
          disabled={mutate.isPending}
          onClick={() => {
            form.reset()
            setCopies([])
          }}
        >
          {t('Reset')}
        </Button>
        {props.canWrite && (
          <Button
            type='button'
            disabled={disabled || (!!pool && !dirty)}
            onClick={() => void save()}
          >
            {pool ? t('Save') : t('Create resolution pool')}
          </Button>
        )}
      </div>
      <ConfirmDialog
        open={confirm !== null}
        onOpenChange={(open) => {
          if (!open && !mutate.isPending) setConfirm(null)
        }}
        destructive
        isLoading={mutate.isPending}
        title={
          confirm === 'restore'
            ? t('Restore inheritance')
            : t('Apply resolution settings?')
        }
        desc={
          confirm === 'restore'
            ? t(
                'Remove this resolution pool and use the inherited routing policy?'
              )
            : t(
                'This replaces the selected pools. Pools without enabled channels reject all requests.'
              )
        }
        confirmText={
          confirm === 'restore' ? t('Restore inheritance') : t('Save')
        }
        handleConfirm={() => {
          if (confirm === 'restore') mutate.mutate('restore')
          else void form.handleSubmit((values) => mutate.mutate(values))()
        }}
      />
    </>
  )
}
