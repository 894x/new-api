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
import { useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldTitle } from '@/components/ui/field'
import { Form } from '@/components/ui/form'
import { ParamOverrideEditorDialog } from '@/features/channels/components/dialogs/param-override-editor-dialog'
import { ParameterCapabilityEditorDialog } from '@/features/channels/components/dialogs/parameter-capability-editor-dialog'
import { RequestHeaderOverrideSettings } from '@/features/channels/components/request-header-override-settings'
import { ResponseOverrideSettings } from '@/features/channels/components/response-override-settings'
import { channelFormSchema } from '@/features/channels/lib/channel-form'
import { UserCapabilityPreviewDialog } from '@/features/users/components/user-capability-preview'
import {
  createServerError,
  getServerErrorMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'

import {
  getModelRequestPolicy,
  saveModelRequestPolicy,
  type ModelRequestPolicy,
} from '../api'
import { modelsQueryKeys } from '../lib/query-keys'

export function ModelRequestPolicyPanel(props: {
  modelName: string
  onDirtyChange: (dirty: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const query = useQuery({
    queryKey: [...modelsQueryKeys.all, 'request-policy', props.modelName],
    queryFn: async () => {
      const response = requireServerSuccess(
        await getModelRequestPolicy(props.modelName)
      )
      if (!response.data) {
        throw createServerError(response, t('Failed to load model'))
      }
      return response.data
    },
  })
  if (query.isPending) return <LoadingState />
  if (query.isError) {
    return (
      <ErrorState
        description={query.error.message}
        onRetry={() => void query.refetch()}
      />
    )
  }
  return (
    <RequestPolicyEditor
      key={props.modelName}
      policy={query.data}
      modelName={props.modelName}
      onDirtyChange={props.onDirtyChange}
      onSave={async (policy) => {
        requireServerSuccess(await saveModelRequestPolicy(policy))
        await queryClient.invalidateQueries({ queryKey: modelsQueryKeys.all })
      }}
    />
  )
}

const policySchema = z.object({
  parameter_capabilities: channelFormSchema.shape.parameter_capabilities,
  param_override: channelFormSchema.shape.param_override,
  header_override: channelFormSchema.shape.header_override,
  response_header_override: channelFormSchema.shape.response_header_override,
  response_body_override: channelFormSchema.shape.response_body_override,
})

type PolicyValues = z.infer<typeof policySchema>

export function RequestPolicyEditor(props: {
  policy: ModelRequestPolicy
  modelName: string
  userScope?: { userId: number; group: string }
  readOnly?: boolean
  onDirtyChange: (dirty: boolean) => void
  onSavingChange?: (saving: boolean) => void
  onSave: (policy: ModelRequestPolicy) => Promise<void>
}) {
  const { t } = useTranslation()
  const form = useForm<PolicyValues>({
    resolver: zodResolver(policySchema),
    defaultValues: {
      parameter_capabilities: JSON.stringify(
        props.policy.parameter_capabilities ?? {},
        null,
        2
      ),
      param_override: JSON.stringify(
        props.policy.param_override ?? {},
        null,
        2
      ),
      header_override:
        JSON.stringify(props.policy.header_override, null, 2) ?? '',
      response_header_override:
        JSON.stringify(props.policy.response_header_override, null, 2) ?? '',
      response_body_override:
        JSON.stringify(props.policy.response_body_override, null, 2) ?? '',
    },
  })
  const capabilities = form.watch('parameter_capabilities') || '{}'
  const overrides = form.watch('param_override') || '{}'
  const [editor, setEditor] = useState<
    'capabilities' | 'overrides' | 'preview' | null
  >(null)
  const dirty = form.formState.isDirty
  const onDirtyChange = props.onDirtyChange
  useEffect(() => onDirtyChange(dirty), [dirty, onDirtyChange])

  const save = useMutation({
    meta: { errorToast: false },
    mutationFn: async (values: PolicyValues) => {
      if (props.readOnly) {
        throw new Error(t('No permission to perform this action'))
      }
      await props.onSave({
        model: props.modelName,
        parameter_capabilities: JSON.parse(
          values.parameter_capabilities || '{}'
        ),
        param_override: JSON.parse(values.param_override || '{}'),
        header_override: JSON.parse(values.header_override?.trim() || '{}'),
        response_header_override: JSON.parse(
          values.response_header_override?.trim() || '{}'
        ),
        response_body_override: JSON.parse(
          values.response_body_override?.trim() || '{}'
        ),
      })
    },
    onSuccess: (_, values) => {
      form.reset(values)
      props.onDirtyChange(false)
      toast.success(t('Saved successfully'))
    },
  })
  const onSavingChange = props.onSavingChange
  useEffect(
    () => onSavingChange?.(save.isPending),
    [onSavingChange, save.isPending]
  )
  const disabled = save.isPending || props.readOnly

  return (
    <Form {...form}>
      <div
        className={
          props.userScope
            ? 'flex min-w-0 flex-col gap-4'
            : 'flex min-h-0 flex-1 flex-col gap-4 overflow-auto p-4'
        }
      >
        <Alert>
          <AlertDescription>
            {!props.userScope &&
              t(
                'Rules match the public model name. Channel capabilities take precedence over model defaults.'
              )}{' '}
            {t(
              'For each parameter path or header name, user rules replace channel rules, and channel rules replace model defaults. Operations in the selected layer keep their order.'
            )}
          </AlertDescription>
        </Alert>
        <FieldGroup>
          <Field>
            <FieldTitle>{t('Parameter capabilities')}</FieldTitle>
            {props.userScope && (
              <p className='text-muted-foreground text-sm'>
                {t(
                  'A user rule replaces the entire rule for that parameter. Other parameters keep their model and channel settings.'
                )}
              </p>
            )}
            <div className='flex flex-wrap gap-2'>
              <Button
                type='button'
                variant='outline'
                className='flex-1'
                onClick={() => setEditor('capabilities')}
                disabled={disabled}
              >
                {t('Configure capabilities')}
              </Button>
              {props.userScope && (
                <Button
                  type='button'
                  variant='outline'
                  className='flex-1'
                  disabled={save.isPending}
                  onClick={() => setEditor('preview')}
                >
                  {t('Preview effective capabilities')}
                </Button>
              )}
            </div>
            <pre className='max-h-48 overflow-auto rounded-md border p-3 text-xs break-all whitespace-pre-wrap'>
              {capabilities}
            </pre>
          </Field>
          <Field>
            <FieldTitle>{t('Parameter Override')}</FieldTitle>
            <Button
              type='button'
              variant='outline'
              onClick={() => setEditor('overrides')}
              disabled={disabled}
            >
              {t('Configure parameter overrides')}
            </Button>
            <pre className='max-h-48 overflow-auto rounded-md border p-3 text-xs break-all whitespace-pre-wrap'>
              {overrides}
            </pre>
          </Field>
          <RequestHeaderOverrideSettings disabled={disabled} />
          <ResponseOverrideSettings disabled={disabled} />
        </FieldGroup>
        {save.isError && (
          <Alert variant='destructive'>
            <AlertDescription>
              {getServerErrorMessage(save.error, t('Operation failed'))}
            </AlertDescription>
          </Alert>
        )}
        <div className='flex flex-wrap justify-end gap-2'>
          <Button
            type='button'
            variant='outline'
            disabled={disabled}
            onClick={() => {
              form.setValue('parameter_capabilities', '{}', {
                shouldDirty: true,
              })
              form.setValue('param_override', '{}', { shouldDirty: true })
              form.setValue('header_override', '', { shouldDirty: true })
              form.setValue('response_header_override', '', {
                shouldDirty: true,
              })
              form.setValue('response_body_override', '', { shouldDirty: true })
              form.clearErrors()
            }}
          >
            {t('Clear all')}
          </Button>
          <Button
            type='button'
            disabled={!dirty || disabled}
            onClick={() =>
              void form.handleSubmit((values) => save.mutate(values))()
            }
          >
            {save.isPending ? t('Saving...') : t('Save')}
          </Button>
        </div>
        {props.userScope && editor === 'preview' && (
          <UserCapabilityPreviewDialog
            userId={props.userScope.userId}
            group={props.userScope.group}
            model={props.modelName}
            capabilities={JSON.parse(capabilities)}
            onClose={() => setEditor(null)}
          />
        )}
        {editor === 'capabilities' && (
          <ParameterCapabilityEditorDialog
            modelScope
            userScope={!!props.userScope}
            open
            value={capabilities}
            models={[props.modelName]}
            paramOverrideConfigured={
              Object.keys(JSON.parse(overrides)).length > 0
            }
            onOpenChange={(open) => {
              if (!open) setEditor(null)
            }}
            onSave={(value) => {
              form.setValue('parameter_capabilities', value || '{}', {
                shouldDirty: true,
              })
              setEditor(null)
            }}
          />
        )}
        {editor === 'overrides' && (
          <ParamOverrideEditorDialog
            open
            value={overrides}
            onOpenChange={(open) => {
              if (!open) setEditor(null)
            }}
            onSave={(value) => {
              form.setValue('param_override', value || '{}', {
                shouldDirty: true,
              })
              setEditor(null)
            }}
          />
        )}
      </div>
    </Form>
  )
}
