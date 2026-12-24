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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Combobox } from '@/components/ui/combobox'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { canAccessUserGroupConfig } from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

import { getUserRequestPolicies, saveUserRequestPolicy } from '../api'

const RequestPolicyEditor = lazy(async () => ({
  default: (
    await import('@/features/models/components/model-request-policy-panel')
  ).RequestPolicyEditor,
}))

export function UserRequestPolicyDialog(props: {
  userId: number
  username: string
  userRole: number
  group?: string
  model?: string
  readOnly?: boolean
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const actor = useAuthStore((state) => state.auth.user)
  const canRead = canAccessUserGroupConfig(actor, props.userRole)
  const canWrite =
    !props.readOnly && canAccessUserGroupConfig(actor, props.userRole, 'write')
  const [group, setGroup] = useState(props.group)
  const [model, setModel] = useState(props.model)
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const [discard, setDiscard] = useState(false)
  const queryKey = ['user-request-policy', props.userId] as const
  const query = useQuery({
    queryKey,
    queryFn: () => getUserRequestPolicies(props.userId),
    enabled: canRead,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    gcTime: 0,
    meta: { errorToast: false },
  })
  if (!canRead) return null
  const policies = query.data?.policies ?? []
  const groups = query.data?.groups ?? {}
  const configuredGroups = new Set(policies.map((rule) => rule.routing_group))
  const groupNames = [
    ...new Set([...configuredGroups, ...Object.keys(groups).sort()]),
  ]
  const selectedGroup = group ?? groupNames[0]
  const configuredModels = new Set(
    policies
      .filter((rule) => rule.routing_group === selectedGroup)
      .map((rule) => rule.model)
  )
  const models = [
    ...new Set([...configuredModels, ...(groups[selectedGroup] ?? [])]),
  ]
  const selectedModel = model ?? models[0]
  const current = policies.find(
    (rule) =>
      rule.routing_group === selectedGroup && rule.model === selectedModel
  )

  return (
    <>
      <Dialog
        open
        onOpenChange={(open) => {
          if (open || saving) return
          if (dirty) setDiscard(true)
          else props.onClose()
        }}
        title={t('Request and response overrides')}
        description={t(
          'These rules apply only to {{username}} in the selected API group and model.',
          { username: props.username }
        )}
        contentClassName='sm:max-w-3xl'
        bodyClassName='space-y-4'
      >
        {query.isPending && <LoadingState />}
        {query.isError && <ErrorState onRetry={() => void query.refetch()} />}
        {query.isSuccess && !selectedModel && (
          <EmptyState title={t('No available models')} />
        )}
        {query.isSuccess && selectedModel && selectedGroup && (
          <>
            <FieldGroup className='grid min-w-0 gap-3 sm:grid-cols-2'>
              <Field className='min-w-0'>
                <FieldLabel htmlFor='override-api-group'>
                  {t('API group')}
                </FieldLabel>
                <Combobox
                  id='override-api-group'
                  aria-label={t('API group')}
                  value={selectedGroup}
                  disabled={dirty || saving || !!props.group}
                  options={groupNames.map((value) => ({
                    value,
                    label: configuredGroups.has(value)
                      ? `${value} · ${t('Configured')}`
                      : value,
                  }))}
                  onValueChange={(value) => {
                    if (!value || value === selectedGroup) return
                    setGroup(value)
                    setModel(undefined)
                  }}
                />
              </Field>
              <Field className='min-w-0'>
                <FieldLabel htmlFor='override-model'>{t('Model')}</FieldLabel>
                <Combobox
                  id='override-model'
                  aria-label={t('Model')}
                  value={selectedModel}
                  disabled={dirty || saving || !!props.model}
                  options={models.map((value) => ({
                    value,
                    label: configuredModels.has(value)
                      ? `${value} · ${t('Configured')}`
                      : value,
                  }))}
                  onValueChange={(value) => {
                    if (value) setModel(value)
                  }}
                />
              </Field>
            </FieldGroup>
            <Suspense fallback={<LoadingState />}>
              <RequestPolicyEditor
                key={JSON.stringify([
                  selectedGroup,
                  selectedModel,
                  current?.revision,
                ])}
                userScope={{ userId: props.userId, group: selectedGroup }}
                policy={current ?? { model: selectedModel }}
                modelName={selectedModel}
                readOnly={!canWrite}
                onDirtyChange={setDirty}
                onSavingChange={setSaving}
                onSave={async (values) => {
                  if (
                    !canAccessUserGroupConfig(
                      useAuthStore.getState().auth.user,
                      props.userRole,
                      'write'
                    )
                  ) {
                    throw new Error(t('No permission to perform this action'))
                  }
                  await saveUserRequestPolicy(props.userId, {
                    ...values,
                    routing_group: selectedGroup,
                    revision: current?.revision ?? '',
                  })
                  await client.invalidateQueries({
                    queryKey,
                    refetchType: 'none',
                  })
                  props.onClose()
                }}
              />
            </Suspense>
          </>
        )}
      </Dialog>
      <ConfirmDialog
        open={discard}
        onOpenChange={setDiscard}
        title={t('Discard unsaved changes?')}
        desc={t('Your changes have not been saved.')}
        confirmText={t('Discard changes')}
        handleConfirm={props.onClose}
      />
    </>
  )
}
