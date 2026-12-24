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
import { useEffect, useMemo, useState } from 'react'
import {
  useController,
  useFieldArray,
  useForm,
  useFormContext,
  useWatch,
} from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { StaticDataTable } from '@/components/data-table'
import {
  SideDrawerSection,
  SideDrawerSectionHeader,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { ChevronDown, Loader2, Plus, Trash2 } from '@/components/icons'
import { RateLimitUsage } from '@/components/rate-limit-usage'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Combobox } from '@/components/ui/combobox'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import {
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { UserRoutingSummary } from '@/features/model-routing/user-summary'
import { GroupModelSpecialRatioEditor } from '@/features/system-settings/models/group-model-special-ratio-editor'
import {
  billingGroupModelRatiosSchema,
  customerFixedPricesSchema,
} from '@/features/system-settings/models/lib/group-model-special-ratios'
import { RateLimitModelRulesEditor } from '@/features/system-settings/request-limits/rate-limit-model-rules-editor'
import { MAX_REQUEST_RATE_LIMIT } from '@/features/system-settings/request-limits/rate-limit-validation'
import { toIntlLocale } from '@/i18n/languages'
import {
  ADMIN_PERMISSION_ACTIONS,
  canAccessUserGroupConfig,
} from '@/lib/admin-permissions'
import { formatNumber } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import {
  createDedicatedUserGroup,
  getUserGroupConfig,
  getUserRateLimitUsage,
  updateUserGroupConfig,
} from '../api'
import { USER_ROLE } from '../constants'
import type { User, UserGroupConfig } from '../types'
import { UserRequestPolicyDialog } from './user-request-policy-dialog'
import { useUsers } from './users-provider'

const createSchema = (t: (key: string) => string) =>
  z
    .object({
      discounts: z.array(
        z.object({
          targetGroup: z.string().min(1, t('Value is required')),
          ratio: z.number().min(0, t('Must be ≥ 0')).nullable(),
          modelRatios: billingGroupModelRatiosSchema.valueType,
          fixedPrices: customerFixedPricesSchema,
        })
      ),
      rateLimitEnabled: z.boolean(),
      maxRequests: z.number().int().min(0).max(MAX_REQUEST_RATE_LIMIT),
      maxSuccess: z.number().int().min(1).max(MAX_REQUEST_RATE_LIMIT),
      maxTPM: z.number().int().min(0).max(2147483647),
      models: z.array(
        z.object({
          modelName: z.string().trim().min(1, t('Value is required')),
          rpm: z.number().int().min(0).max(MAX_REQUEST_RATE_LIMIT).nullable(),
          tpm: z.number().int().min(0).max(2147483647).nullable(),
        })
      ),
    })
    .superRefine((values, context) => {
      const discountGroups = new Set<string>()
      values.discounts.forEach((entry, index) => {
        if (discountGroups.has(entry.targetGroup)) {
          context.addIssue({
            code: 'custom',
            path: ['discounts', index, 'targetGroup'],
            message: t('Values must be unique'),
          })
        }
        discountGroups.add(entry.targetGroup)
      })
      const rateLimitModels = new Set<string>()
      values.models.forEach((entry, index) => {
        if (rateLimitModels.has(entry.modelName)) {
          context.addIssue({
            code: 'custom',
            path: ['models', index, 'modelName'],
            message: t('Values must be unique'),
          })
        }
        rateLimitModels.add(entry.modelName)
      })
    })

type FormValues = z.infer<ReturnType<typeof createSchema>>

const emptyValues: FormValues = {
  discounts: [],
  rateLimitEnabled: false,
  maxRequests: 0,
  maxSuccess: 1,
  maxTPM: 0,
  models: [],
}

function toFormValues(config: UserGroupConfig): FormValues {
  const groups = new Set([
    ...Object.keys(config.discounts),
    ...Object.keys(config.model_discounts ?? {}),
    ...Object.keys(config.model_prices ?? {}),
  ])
  return {
    discounts: [...groups].map((targetGroup) => ({
      targetGroup,
      ratio: config.discounts[targetGroup] ?? null,
      modelRatios: config.model_discounts?.[targetGroup] ?? {},
      fixedPrices: config.model_prices?.[targetGroup] ?? {},
    })),
    rateLimitEnabled: config.rate_limit_enabled,
    maxRequests: config.rate_limit.limits[0],
    maxSuccess: config.rate_limit.limits[1],
    maxTPM: config.rate_limit.limits[2],
    models: Object.entries(config.rate_limit.models).map(
      ([modelName, limits]) => ({
        modelName,
        rpm: limits.rpm ?? null,
        tpm: limits.tpm ?? null,
      })
    ),
  }
}

function BillingGroupDiscount(props: {
  userId: number
  editingPrice: boolean
  onEditingChange: (editing: boolean) => void
  index: number
  groupOptions: { value: string; label: string }[]
  disabled: boolean
  onRemove: () => void
}) {
  const { t, i18n } = useTranslation()
  const { control } = useFormContext<FormValues>()
  const index = props.index
  const group = useWatch({ control, name: `discounts.${index}.targetGroup` })
  const { field: models } = useController({
    control,
    name: `discounts.${index}.modelRatios`,
  })
  const { field: fixedPrices } = useController({
    control,
    name: `discounts.${index}.fixedPrices`,
  })
  const count = new Set([
    ...Object.keys(models.value),
    ...Object.keys(fixedPrices.value),
  ]).size
  const [open, setOpen] = useState(count > 0)
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)

  return (
    <Collapsible
      render={<TableBody />}
      aria-label={
        group ? t('Rules for {{group}}', { group }) : t('Billing group')
      }
      open={open}
      onOpenChange={setOpen}
    >
      <TableRow>
        <TableCell className='px-1 whitespace-normal'>
          <FormField
            control={control}
            name={`discounts.${index}.targetGroup`}
            render={({ field }) => (
              <FormItem className='min-w-0 grid-cols-1'>
                <FormLabel className='sr-only'>{t('Billing group')}</FormLabel>
                <FormControl>
                  <Combobox
                    className='peer col-start-1 row-start-1 h-full [&_[data-slot=input-group-addon]]:py-0 [&_input]:text-ellipsis max-sm:[&_input[aria-expanded=false]]:text-transparent'
                    popupClassName='max-sm:w-72'
                    disabled={props.disabled || props.editingPrice}
                    options={props.groupOptions}
                    value={field.value || null}
                    onValueChange={(value) => field.onChange(value ?? '')}
                    placeholder={t('Select a group')}
                  />
                </FormControl>
                {/* Let narrow cells wrap the selected name while keeping the search input interactive. */}
                {field.value && (
                  <span
                    aria-hidden='true'
                    className='pointer-events-none relative col-start-1 row-start-1 self-center py-1 pr-8 pl-2 leading-tight text-balance wrap-anywhere break-keep peer-has-disabled:opacity-50 peer-has-[[aria-expanded=true]]:invisible sm:hidden'
                  >
                    {field.value}
                  </span>
                )}
                <FormMessage />
              </FormItem>
            )}
          />
        </TableCell>
        <TableCell className='px-1 whitespace-normal'>
          <FormField
            control={control}
            name={`discounts.${index}.ratio`}
            render={({ field }) => (
              <FormItem>
                <FormLabel className='sr-only'>{t('Ratio')}</FormLabel>
                <FormControl>
                  <Input
                    className='px-2'
                    disabled={props.disabled}
                    type='number'
                    min={0}
                    step='any'
                    placeholder={t('Inherit')}
                    {...field}
                    value={field.value ?? ''}
                    onChange={(event) =>
                      field.onChange(
                        event.target.value === ''
                          ? null
                          : event.target.valueAsNumber
                      )
                    }
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
        </TableCell>
        <TableCell className='px-1'>
          <div className='flex items-center justify-end gap-1'>
            <CollapsibleTrigger
              disabled={!group || props.editingPrice}
              render={
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  title={t('Model Pricing')}
                  className='text-muted-foreground min-w-0 shrink px-1.5 aria-disabled:opacity-50'
                />
              }
            >
              <span className='truncate max-sm:sr-only'>
                {t('Model Pricing')}
              </span>
              {count > 0 && (
                <span className='tabular-nums'>
                  ({formatNumber(count, locale)})
                </span>
              )}
              <ChevronDown
                aria-hidden='true'
                className='transition-transform group-aria-expanded/button:rotate-180'
              />
            </CollapsibleTrigger>
            <Button
              type='button'
              variant='ghost'
              size='icon-sm'
              aria-label={
                group ? t('Remove {{group}}', { group }) : t('Remove')
              }
              disabled={props.disabled || props.editingPrice}
              onClick={props.onRemove}
            >
              <Trash2 />
            </Button>
          </div>
        </TableCell>
      </TableRow>
      {group && (
        <CollapsibleContent render={<TableRow />}>
          <TableCell colSpan={3} className='px-2 whitespace-normal'>
            <GroupModelSpecialRatioEditor
              key={props.disabled ? 'read-only' : 'editable'}
              fixedGroup={group}
              customer={{
                userId: props.userId,
                onEditingChange: props.onEditingChange,
                prices: fixedPrices.value,
                onChange: fixedPrices.onChange,
              }}
              value={{ [group]: models.value }}
              onChange={(value) => models.onChange(value[group] ?? {})}
              disabled={props.disabled}
            />
          </TableCell>
        </CollapsibleContent>
      )}
    </Collapsible>
  )
}

function UserRateLimitUsage(props: { config: UserGroupConfig }) {
  const { t } = useTranslation()
  const [model, setModel] = useState('')
  const [selected, setSelected] = useState('')
  const usage = useQuery({
    queryKey: [
      'user-rate-limit-usage',
      props.config.user_id,
      props.config.group,
      selected,
    ],
    queryFn: () => getUserRateLimitUsage(props.config.user_id, selected),
    enabled: Boolean(selected),
    refetchInterval: 5000,
  })
  const data = usage.data
  return (
    <div className='space-y-2'>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Live usage reflects saved limits over the last 60 seconds. Reserved tokens are replaced by actual usage on completion.'
        )}
      </p>
      <div className='flex items-center gap-2'>
        <Combobox
          aria-label={t('Check model usage')}
          placeholder={t('Model')}
          className='min-w-0 flex-1'
          options={Object.keys(props.config.rate_limit.models ?? {}).map(
            (value) => ({ value, label: value })
          )}
          allowCustomValue
          maxLength={255}
          value={model}
          onValueChange={(value) => {
            setModel(value ?? '')
            setSelected('')
          }}
        />
        <Button
          type='button'
          variant='outline'
          disabled={!model.trim() || usage.isFetching}
          onClick={() => {
            if (selected === model.trim()) {
              void usage.refetch()
            } else {
              setSelected(model.trim())
            }
          }}
        >
          {t('Check usage')}
        </Button>
      </div>
      {selected && usage.isError && (
        <p role='alert'>{t('Usage unavailable')}</p>
      )}
      {selected && data && !usage.isError && (
        <div className='grid gap-3 text-sm sm:grid-cols-3'>
          {data.limits.every((limit) => limit === 0) && <p>{t('Unlimited')}</p>}
          {data.limits[0] > 0 && (
            <div>
              {t('RPM')}
              <RateLimitUsage
                snapshot={data.requests}
                kind='rpm'
                limit={data.limits[0]}
              />
            </div>
          )}
          {data.limits[1] > 0 && (
            <div>
              {t('Max successful requests')}
              <RateLimitUsage
                snapshot={data.requests}
                kind='tpm'
                limit={data.limits[1]}
              />
            </div>
          )}
          {data.limits[2] > 0 && (
            <div>
              {t('TPM')}
              <RateLimitUsage
                snapshot={data.tokens}
                kind='tpm'
                limit={data.limits[2]}
              />
            </div>
          )}
        </div>
      )}
    </div>
  )
}

type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
  user?: User
}

export function UserGroupConfigDrawer({ open, onOpenChange, user }: Props) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const { setCurrentRow, triggerRefresh } = useUsers()
  const currentUser = useAuthStore((state) => state.auth.user)
  const canRead = !!user && canAccessUserGroupConfig(currentUser, user.role)
  const canWrite =
    !!user &&
    canAccessUserGroupConfig(
      currentUser,
      user.role,
      ADMIN_PERMISSION_ACTIONS.WRITE
    )
  const [confirmDedicatedOpen, setConfirmDedicatedOpen] = useState(false)
  const [channelsVisited, setChannelsVisited] = useState(false)
  const [policyOpen, setPolicyOpen] = useState(false)
  const [editingPriceId, setEditingPriceId] = useState<string | null>(null)
  const form = useForm<FormValues>({
    resolver: zodResolver(createSchema(t)),
    defaultValues: emptyValues,
  })
  const discounts = useFieldArray({ control: form.control, name: 'discounts' })
  const query = useQuery({
    queryKey: ['user-group-config', user?.id],
    queryFn: async () => {
      if (!user) throw new Error('User is required')
      if (
        !canAccessUserGroupConfig(useAuthStore.getState().auth.user, user.role)
      ) {
        throw new Error(t('No permission to perform this action'))
      }
      return requireServerSuccess(await getUserGroupConfig(user.id))
    },
    enabled: open && canRead,
  })
  const config = query.data?.data

  useEffect(() => {
    if (!canWrite) setEditingPriceId(null)
  }, [canWrite])

  useEffect(() => {
    setEditingPriceId(null)
    if (open && config) {
      form.reset(toFormValues(config))
    }
    if (!open) {
      setChannelsVisited(false)
      setPolicyOpen(false)
      form.reset(emptyValues)
    }
  }, [config, form, open])

  const groupOptions = useMemo(
    () =>
      Object.keys(config?.available_group_ratios ?? {})
        .sort((left, right) => left.localeCompare(right))
        .map((name) => ({ value: name, label: name })),
    [config?.available_group_ratios]
  )

  const save = useMutation({
    mutationFn: async (values: FormValues) => {
      if (!user) throw new Error('User is required')
      if (
        !canAccessUserGroupConfig(
          useAuthStore.getState().auth.user,
          user.role,
          ADMIN_PERMISSION_ACTIONS.WRITE
        )
      ) {
        throw new Error(t('No permission to perform this action'))
      }
      if (!config) throw new Error('Configuration is required')
      const result = await updateUserGroupConfig(user.id, {
        group: config.group,
        revision: config.revision,
        discounts: Object.fromEntries(
          values.discounts.flatMap(({ targetGroup, ratio }) =>
            ratio === null ? [] : [[targetGroup, ratio] as const]
          )
        ),
        model_discounts: Object.fromEntries(
          values.discounts
            .filter((item) => Object.keys(item.modelRatios).length > 0)
            .map((item) => [item.targetGroup, item.modelRatios])
        ),
        model_prices: Object.fromEntries(
          values.discounts
            .filter((item) => Object.keys(item.fixedPrices).length > 0)
            .map((item) => [item.targetGroup, item.fixedPrices])
        ),
        rate_limit_enabled: values.rateLimitEnabled,
        rate_limit: {
          limits: [values.maxRequests, values.maxSuccess, values.maxTPM],
          models: Object.fromEntries(
            values.models.map((item) => [
              item.modelName,
              {
                ...(item.rpm === null ? {} : { rpm: item.rpm }),
                ...(item.tpm === null ? {} : { tpm: item.tpm }),
              },
            ])
          ),
        },
      })
      return requireServerSuccess(result)
    },
    onSuccess: (result) => {
      if (result.data) {
        queryClient.setQueryData(
          ['user-group-config', result.data.user_id],
          result
        )
      }
      void queryClient.invalidateQueries({ queryKey: ['pricing'] })
      void queryClient.invalidateQueries({ queryKey: ['token-cost-pricing'] })
      toast.success(t('Customer group configuration saved'))
      triggerRefresh()
      onOpenChange(false)
    },
    onError: (error) => handleServerError(error, t('Failed to save')),
  })

  const createDedicated = useMutation({
    mutationFn: async () => {
      if (!user || !config) throw new Error('Configuration is required')
      if (
        !canAccessUserGroupConfig(
          useAuthStore.getState().auth.user,
          user.role,
          ADMIN_PERMISSION_ACTIONS.WRITE
        )
      ) {
        throw new Error(t('No permission to perform this action'))
      }
      return requireServerSuccess(
        await createDedicatedUserGroup(user.id, config.group, config.revision)
      )
    },
    onSuccess: (result) => {
      setConfirmDedicatedOpen(false)
      if (result.data && user) {
        const createdGroup = result.data.group
        queryClient.setQueryData(['user-group-config', user.id], result)
        setCurrentRow((current) =>
          current?.id === user.id
            ? { ...current, group: createdGroup }
            : current
        )
      }
      triggerRefresh()
      toast.success(t('Dedicated customer group created'))
    },
    onError: (error) => handleServerError(error, t('Failed to create group')),
  })

  const isDedicatedGroup = config?.is_dedicated_group ?? false
  if (!canRead) return null
  const editingDisabled = !canWrite || save.isPending
  const editingPrice = canWrite && editingPriceId !== null

  return (
    <>
      <Sheet open={open} onOpenChange={onOpenChange}>
        <SheetContent
          className={sideDrawerContentClassName('sm:max-w-[760px]')}
        >
          <SheetHeader className={sideDrawerHeaderClassName()}>
            <SheetTitle>{t('Customer group configuration')}</SheetTitle>
            <SheetDescription>
              {config
                ? t(
                    'Configure policies for {{username}} using user group {{group}}.',
                    {
                      username: config.username,
                      group: config.group,
                    }
                  )
                : t(
                    'Configure discounts, rate limits, and model channel pools.'
                  )}
            </SheetDescription>
          </SheetHeader>

          {query.isPending && (
            <div className='flex min-h-0 flex-1 items-center justify-center'>
              <Loader2 className='text-muted-foreground size-6 animate-spin' />
            </div>
          )}
          {query.isError && !query.isPending && (
            <div className='flex min-h-0 flex-1 flex-col items-center justify-center gap-3 p-6'>
              <p className='text-destructive text-sm'>{t('Failed to load')}</p>
              <Button variant='outline' onClick={() => query.refetch()}>
                {t('Retry')}
              </Button>
            </div>
          )}
          {!query.isPending && !query.isError && (
            <Form {...form}>
              <form
                id='user-group-config-form'
                aria-label={t('Customer group configuration')}
                className={sideDrawerFormClassName()}
                onSubmit={form.handleSubmit((values) => {
                  if (!editingPrice) save.mutate(values)
                })}
              >
                {config && (
                  <Alert>
                    <AlertDescription>
                      {t(
                        'Group {{group}} is used by {{count}} user(s). Discounts, prices and rate limits apply to everyone in this group.',
                        { group: config.group, count: config.group_user_count }
                      )}
                    </AlertDescription>
                  </Alert>
                )}
                {config &&
                  user?.role === USER_ROLE.USER &&
                  !isDedicatedGroup && (
                    <div className='flex flex-wrap items-center justify-between gap-3 rounded-xl bg-[var(--console-surface-subtle)] p-3.5'>
                      <p className='text-muted-foreground text-sm'>
                        {t(
                          'Create a dedicated group named {{group}} and copy the current policies.',
                          {
                            group: config.dedicated_group_name,
                          }
                        )}
                      </p>
                      <Button
                        type='button'
                        variant='outline'
                        disabled={
                          !canWrite ||
                          editingPrice ||
                          form.formState.isDirty ||
                          createDedicated.isPending
                        }
                        onClick={() => setConfirmDedicatedOpen(true)}
                      >
                        {t('Create dedicated group')}
                      </Button>
                      {form.formState.isDirty && (
                        <p className='text-muted-foreground w-full text-xs'>
                          {t(
                            'Save or discard policy changes before creating a dedicated group.'
                          )}
                        </p>
                      )}
                    </div>
                  )}
                <Tabs
                  defaultValue='discounts'
                  onValueChange={(value) => {
                    if (value === 'channels') setChannelsVisited(true)
                  }}
                >
                  <TabsList className='grid w-full grid-cols-3'>
                    <TabsTrigger value='discounts'>
                      {t('Discounts')}
                    </TabsTrigger>
                    <TabsTrigger value='rate-limits' disabled={editingPrice}>
                      {t('Rate limits')}
                    </TabsTrigger>
                    <TabsTrigger value='channels' disabled={editingPrice}>
                      {t('Channels')}
                    </TabsTrigger>
                  </TabsList>

                  <TabsContent value='discounts' className='space-y-5 pt-5'>
                    <SideDrawerSection>
                      <SideDrawerSectionHeader
                        title={t('Specified group discounts')}
                        description={t(
                          'Set the ratio charged when this user group uses each billing group. Unconfigured billing groups keep their base ratio.'
                        )}
                      />
                      {discounts.fields.length > 0 && (
                        <StaticDataTable
                          className='p-1.5 sm:p-2'
                          tableClassName='table-fixed'
                          tableProps={{
                            'aria-label': t('Specified group discounts'),
                            compact: true,
                          }}
                        >
                          <TableHeader>
                            <TableRow>
                              <TableHead className='px-2 whitespace-normal'>
                                {t('Billing group')}
                              </TableHead>
                              <TableHead className='w-20 px-2 wrap-anywhere whitespace-normal sm:w-28'>
                                {t('Ratio')}
                              </TableHead>
                              <TableHead className='w-24 px-2 text-right sm:w-48'>
                                {t('Actions')}
                              </TableHead>
                            </TableRow>
                          </TableHeader>
                          {discounts.fields.map((item, index) => (
                            <BillingGroupDiscount
                              userId={user.id}
                              key={item.id}
                              index={index}
                              groupOptions={groupOptions}
                              editingPrice={
                                editingPrice && editingPriceId === item.id
                              }
                              onEditingChange={(editing) =>
                                setEditingPriceId(editing ? item.id : null)
                              }
                              disabled={
                                editingDisabled ||
                                (editingPrice && editingPriceId !== item.id)
                              }
                              onRemove={() => discounts.remove(index)}
                            />
                          ))}
                        </StaticDataTable>
                      )}
                      <Button
                        type='button'
                        variant='outline'
                        disabled={editingDisabled}
                        onClick={() =>
                          discounts.append({
                            targetGroup: '',
                            ratio: null,
                            modelRatios: {},
                            fixedPrices: {},
                          })
                        }
                      >
                        <Plus /> {t('Add ratio override')}
                      </Button>
                    </SideDrawerSection>
                  </TabsContent>

                  <TabsContent value='rate-limits' className='pt-5'>
                    <SideDrawerSection>
                      <SideDrawerSectionHeader
                        title={t('Group-based rate limits')}
                        description={t(
                          'These limits match the user group, even when an API key selects a different channel group.'
                        )}
                      />
                      {config?.global_rate_limit_enabled && (
                        <UserRateLimitUsage
                          key={config.user_id}
                          config={config}
                        />
                      )}
                      {config && !config.global_rate_limit_enabled && (
                        <Alert>
                          <AlertDescription>
                            {t(
                              'Global model request rate limiting is disabled. These rules will take effect after it is enabled in system settings.'
                            )}
                          </AlertDescription>
                        </Alert>
                      )}
                      <FormField
                        control={form.control}
                        name='rateLimitEnabled'
                        render={({ field }) => (
                          <FormItem className='flex items-center justify-between gap-4 rounded-xl bg-[var(--console-surface-subtle)] p-3.5'>
                            <div>
                              <FormLabel>
                                {t('Enable group rate limit')}
                              </FormLabel>
                              <FormDescription>
                                {t(
                                  'Turn off to inherit the global rate limits.'
                                )}
                              </FormDescription>
                            </div>
                            <FormControl>
                              <Switch
                                disabled={editingDisabled}
                                checked={field.value}
                                onCheckedChange={field.onChange}
                              />
                            </FormControl>
                          </FormItem>
                        )}
                      />
                      <div className='grid gap-4 sm:grid-cols-3'>
                        {(
                          [
                            ['maxRequests', 'Max requests per period'],
                            ['maxSuccess', 'Max successful requests'],
                            ['maxTPM', 'Tokens per minute'],
                          ] as const
                        ).map(([name, label]) => (
                          <FormField
                            key={name}
                            control={form.control}
                            name={name}
                            render={({ field }) => (
                              <FormItem>
                                <FormLabel>{t(label)}</FormLabel>
                                <FormControl>
                                  <Input
                                    type='number'
                                    min={name === 'maxSuccess' ? 1 : 0}
                                    step={1}
                                    disabled={
                                      editingDisabled ||
                                      !form.watch('rateLimitEnabled')
                                    }
                                    {...field}
                                    onChange={(event) =>
                                      field.onChange(Number(event.target.value))
                                    }
                                  />
                                </FormControl>
                                <FormMessage />
                              </FormItem>
                            )}
                          />
                        ))}
                      </div>
                      <fieldset
                        disabled={
                          editingDisabled || !form.watch('rateLimitEnabled')
                        }
                      >
                        <RateLimitModelRulesEditor />
                      </fieldset>
                    </SideDrawerSection>
                  </TabsContent>

                  <TabsContent
                    value='channels'
                    keepMounted
                    className='space-y-5 pt-5'
                  >
                    {user && config && (
                      <SideDrawerSection>
                        <SideDrawerSectionHeader
                          title={t('Request and response overrides')}
                          description={t(
                            'These rules apply only to {{username}} in the selected API group and model.',
                            { username: user.username }
                          )}
                        />
                        <Button
                          type='button'
                          variant='outline'
                          disabled={save.isPending || form.formState.isDirty}
                          onClick={() => setPolicyOpen(true)}
                        >
                          {t('Manage overrides')}
                        </Button>
                      </SideDrawerSection>
                    )}
                    <SideDrawerSection>
                      <SideDrawerSectionHeader
                        title={t('Routing pools')}
                        description={t(
                          'Configure user priorities and weights in the routing pool workspace.'
                        )}
                      />
                      {channelsVisited && user && config && (
                        <UserRoutingSummary
                          key={`${user.id}:${config.group}`}
                          userId={user.id}
                          disabled={save.isPending || form.formState.isDirty}
                        />
                      )}
                    </SideDrawerSection>
                  </TabsContent>
                </Tabs>
              </form>
            </Form>
          )}

          <SheetFooter className={sideDrawerFooterClassName()}>
            <SheetClose render={<Button variant='outline' />}>
              {t('Close')}
            </SheetClose>
            <Button
              type='submit'
              form='user-group-config-form'
              disabled={editingDisabled || editingPrice || !config}
            >
              {save.isPending ? t('Saving...') : t('Save changes')}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>
      {open && policyOpen && user && (
        <UserRequestPolicyDialog
          key={user.id}
          userId={user.id}
          username={user.username}
          userRole={user.role}
          onClose={() => setPolicyOpen(false)}
        />
      )}
      <ConfirmDialog
        open={confirmDedicatedOpen}
        onOpenChange={setConfirmDedicatedOpen}
        title={t('Create dedicated group')}
        desc={t(
          'Move this user to {{group}} and copy the current group policies. Existing user sessions will be signed out.',
          { group: config?.dedicated_group_name ?? '' }
        )}
        confirmText={t('Create dedicated group')}
        isLoading={createDedicated.isPending}
        disabled={!canWrite}
        handleConfirm={() => createDedicated.mutate()}
      />
    </>
  )
}
