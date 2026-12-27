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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { StaticDataTable } from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ROLE } from '@/lib/roles'
import { getServerErrorMessage } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import {
  fixedBodyConflicts,
  policyGroups,
  policyPreview,
} from '../lib/parameter-policy'
import type { PolicyLocation } from '../lib/parameter-release'
import { modelsQueryKeys } from '../lib/query-keys'
import {
  changePolicyRelease,
  type PolicyMigration,
  type ParameterPolicyRelease,
  type PolicyRisk,
  type PublishPolicy,
  type RollbackPolicy,
} from '../parameter-policy-api'
import { ParameterPolicyDraft } from './parameter-policy-draft'
import { ParameterPolicySimulation } from './parameter-policy-simulation'

type DialogProps = {
  model: string
  userId?: number
  group?: string
  review: {
    location?: PolicyLocation
    inherited?: boolean
    report: PolicyMigration
    draft: ParameterPolicyRelease
    tab: 'migration' | 'simulation'
    onPublished: () => void
  }
  onClose: () => void
}

export default function ParameterPolicyDialog(props: DialogProps) {
  const { t } = useTranslation()
  const root = useAuthStore(
    (state) => state.auth.user?.role === ROLE.SUPER_ADMIN
  )
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const [discard, setDiscard] = useState(false)
  if (!root) return null
  const { report } = props.review
  return (
    <>
      <Dialog
        open
        onOpenChange={(open) => {
          if (open || saving) return
          if (dirty) setDiscard(true)
          else props.onClose()
        }}
        title={`${t('Review and publish')} · ${props.model}`}
        description={t(
          'Changes stay in this draft until publication. Existing V1 settings are preserved.'
        )}
        contentClassName='sm:max-w-5xl'
        bodyClassName='space-y-4'
        contentHeight='min(76vh, 820px)'
      >
        <PolicyWorkspace
          report={report}
          review={props.review}
          scopeReady={
            report.sources.user_id === (props.userId ?? 0) &&
            report.sources.model.model === props.model &&
            props.review.draft.model.model === props.model &&
            props.review.draft.user_id === report.sources.user_id &&
            props.review.draft.source_digest === report.sources.source_digest
          }
          group={props.group}
          onClose={props.onClose}
          onDirty={setDirty}
          onSaving={setSaving}
        />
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

function RiskBadge(props: { risk: PolicyRisk }) {
  const { t } = useTranslation()
  if (props.risk === 'green') {
    return <Badge variant='secondary'>{t('Ready')}</Badge>
  }
  if (props.risk === 'yellow') {
    return <Badge variant='outline'>{t('Review required')}</Badge>
  }
  return <Badge variant='destructive'>{t('Publication blocked')}</Badge>
}

function PolicyWorkspace(props: {
  review: DialogProps['review']
  report: PolicyMigration
  scopeReady: boolean
  group?: string
  onClose: () => void
  onDirty: (value: boolean) => void
  onSaving: (value: boolean) => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { sources, active, risk } = props.report
  const sourceChanged =
    !!active && active.source_digest !== sources.source_digest
  const migrateActive = !!active && active.media_mode !== 'support_only'
  const [draft, setDraft] = useState(props.review.draft)
  const [action, setAction] = useState<'publish' | 'rollback' | null>(null)
  const [verified, setVerified] = useState({
    reviewed: false,
    backup_verified: false,
    nodes_ready: false,
  })
  const groups = policyGroups(sources)
  const draftReady = props.scopeReady && draft.media_mode === 'support_only'
  const conflicts = fixedBodyConflicts(sources, draft)
  const review =
    migrateActive ||
    sourceChanged ||
    risk === 'yellow' ||
    draft !== props.report.draft
  const publishable =
    draftReady &&
    !conflicts.length &&
    (risk === 'green' || risk === 'yellow') &&
    !!Object.keys(draft.channels ?? {}).length
  const canPublish =
    publishable &&
    verified.backup_verified &&
    verified.nodes_ready &&
    (!review || verified.reviewed)
  const mutation = useMutation({
    mutationFn: async (input: PublishPolicy | RollbackPolicy) => {
      if (useAuthStore.getState().auth.user?.role !== ROLE.SUPER_ADMIN) {
        throw new Error(t('No permission to perform this action'))
      }
      return changePolicyRelease(input)
    },
    retry: false,
    gcTime: 0,
    meta: { errorToast: false },
    onSuccess: (_result, input) => {
      toast.success(
        'draft' in input ? t('Policy published') : t('Policy rolled back')
      )
      void client.invalidateQueries({ queryKey: modelsQueryKeys.all })
      void client.invalidateQueries({ queryKey: ['user-capability-preview'] })
      props.review.onPublished()
      props.onClose()
    },
    onError: () => setAction(null),
    onSettled: () => props.onSaving(false),
  })
  function confirm() {
    if (!action || mutation.isPending || !props.scopeReady) return
    const expected_revision = sources.active_revision
    if (action === 'publish' && !canPublish) return
    if (action === 'rollback' && !expected_revision) return
    props.onSaving(true)
    mutation.mutate(
      action === 'publish'
        ? { draft, expected_revision, ...verified }
        : {
            model: sources.model.model,
            user_id: sources.user_id,
            expected_revision,
          }
    )
  }
  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center gap-2'>
        <Badge variant='outline'>
          {sources.user_id
            ? `${t('User')} #${sources.user_id}`
            : t('All users')}
        </Badge>
        <RiskBadge risk={risk} />
        <span className='text-muted-foreground text-xs'>
          {t('Current version')}
        </span>
        <code className='text-xs break-all'>
          {sources.active_revision ||
            (props.review.inherited
              ? t('Inherited from the model release')
              : 'V1')}
        </code>
      </div>
      {sourceChanged && (
        <Alert>
          <AlertDescription>
            {t(
              'V1 settings changed. Review the regenerated draft against the active revision before publishing.'
            )}
          </AlertDescription>
        </Alert>
      )}
      {draft.media_mode !== 'support_only' && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t('This policy version cannot be migrated.')}
          </AlertDescription>
        </Alert>
      )}
      <Tabs defaultValue={props.review.tab} className='min-w-0 gap-4'>
        <div className='overflow-x-auto'>
          <TabsList>
            <TabsTrigger value='migration'>{t('Migration report')}</TabsTrigger>
            <TabsTrigger value='draft' disabled={!draftReady}>
              {t('Related rules')}
            </TabsTrigger>
            <TabsTrigger
              value='simulation'
              disabled={!draftReady || risk === 'red'}
            >
              {t('Request simulation')}
            </TabsTrigger>
          </TabsList>
        </div>
        <TabsContent value='migration' className='space-y-3'>
          <StaticDataTable
            tableProps={{ 'aria-label': t('Migration report') }}
            data={props.report.findings ?? []}
            emptyContent={t('No changes')}
            columns={[
              {
                id: 'risk',
                header: t('Status'),
                cell: (finding) => <RiskBadge risk={finding.risk} />,
              },
              {
                id: 'scope',
                header: t('Scope'),
                cell: (finding) => (
                  <code className='break-all whitespace-normal'>
                    {finding.scope}
                  </code>
                ),
              },
              {
                id: 'path',
                header: t('Parameter'),
                cell: (finding) => (
                  <code className='break-all whitespace-normal'>
                    {finding.path ?? '—'}
                  </code>
                ),
              },
              {
                id: 'reason',
                header: t('Reason'),
                cell: (finding) => (
                  <span className='break-words whitespace-normal'>
                    {t(finding.reason)}
                  </span>
                ),
              },
              {
                id: 'before',
                header:
                  migrateActive && !sourceChanged ? t('Current version') : 'V1',
                cell: (finding) => (
                  <code className='break-all whitespace-normal'>
                    {policyPreview(finding.before) ?? '—'}
                  </code>
                ),
              },
              {
                id: 'after',
                header: 'V2',
                cell: (finding) => (
                  <code className='break-all whitespace-normal'>
                    {policyPreview(finding.after) ?? '—'}
                  </code>
                ),
              },
            ]}
          />
          <div className='grid min-w-0 gap-3 md:grid-cols-2'>
            {[
              { label: 'V1', value: sources },
              ...(sourceChanged || migrateActive
                ? [{ label: t('Current version'), value: active }]
                : []),
              { label: t('V2 draft'), value: draft },
            ].map((item) => (
              <div className='min-w-0' key={item.label}>
                <h3 className='mb-2 font-medium'>{item.label}</h3>
                <pre className='bg-muted max-h-56 overflow-auto rounded-md p-3 text-xs break-all whitespace-pre-wrap'>
                  {policyPreview(item.value)}
                </pre>
              </div>
            ))}
          </div>
        </TabsContent>
        <TabsContent value='draft'>
          <ParameterPolicyDraft
            location={props.review.location}
            sources={sources}
            groups={groups}
            draft={draft}
            onChange={(value) => {
              setDraft(value)
              props.onDirty(true)
              setVerified({
                reviewed: false,
                backup_verified: false,
                nodes_ready: false,
              })
              mutation.reset()
            }}
          />
        </TabsContent>
        <TabsContent value='simulation'>
          <ParameterPolicySimulation
            draft={draft}
            group={props.group}
            groups={groups}
          />
        </TabsContent>
      </Tabs>
      {conflicts.length > 0 && (
        <Alert variant='destructive'>
          <AlertDescription>
            {conflicts.map(({ id, fixed }) => (
              <p key={id}>
                #{id} ·{' '}
                {fixed
                  ? t('This plugin requires a fixed request body.')
                  : t('Raw pass-through conflicts with body rewrites.')}
              </p>
            ))}
          </AlertDescription>
        </Alert>
      )}
      {mutation.isError && (
        <Alert variant='destructive'>
          <AlertDescription>
            {getServerErrorMessage(mutation.error, t('Operation failed'))}
          </AlertDescription>
        </Alert>
      )}
      <div className='flex flex-wrap justify-end gap-2 border-t pt-4'>
        {!!sources.active_revision && (
          <Button
            type='button'
            variant='outline'
            disabled={mutation.isPending || !props.scopeReady}
            onClick={() => setAction('rollback')}
          >
            {t('Roll back')}
          </Button>
        )}
        <Button
          type='button'
          disabled={mutation.isPending || !publishable}
          onClick={() => setAction('publish')}
        >
          {t('Publish V2')}
        </Button>
      </div>
      <ConfirmDialog
        open={!!action}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) setAction(null)
        }}
        title={action === 'publish' ? t('Publish V2') : t('Roll back')}
        desc={
          action === 'publish'
            ? t(
                'New requests in this scope will use the draft. In-flight requests keep their current policy.'
              )
            : t(
                'New requests in this scope will return to the previous policy revision.'
              )
        }
        handleConfirm={confirm}
        disabled={action === 'publish' && !canPublish}
        destructive={action === 'rollback'}
        isLoading={mutation.isPending}
      >
        {action === 'publish' && (
          <div className='space-y-3'>
            {(
              [
                [
                  'reviewed',
                  t('I reviewed the behavior changes in this draft.'),
                ],
                [
                  'backup_verified',
                  t('I verified that the online backup can be restored.'),
                ],
                ['nodes_ready', t('All serving nodes can read this revision.')],
              ] as const
            ).map(([key, label]) =>
              key === 'reviewed' && !review ? null : (
                <Field key={key} orientation='horizontal'>
                  <Checkbox
                    id={`release-${key}`}
                    checked={verified[key]}
                    disabled={mutation.isPending}
                    onCheckedChange={(checked) =>
                      setVerified({ ...verified, [key]: checked === true })
                    }
                  />
                  <FieldLabel htmlFor={`release-${key}`}>{label}</FieldLabel>
                </Field>
              )
            )}
          </div>
        )}
      </ConfirmDialog>
    </div>
  )
}
