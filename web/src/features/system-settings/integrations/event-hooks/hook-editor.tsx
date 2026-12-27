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
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { MultiSelect } from '@/components/multi-select'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormField,
  FormItem,
  FormControl,
  FormMessage,
  FormLabel,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

import type { Endpoint, HookInput } from './api'
import { hookSchema, splitValues } from './lib/schema'

const providers = [
  'epay',
  'wechatpay',
  'stripe',
  'creem',
  'waffo',
  'waffo_pancake',
].map((value) => ({ value, label: value }))
type Props = {
  endpoint?: Endpoint
  busy: boolean
  close: () => void
  save: (input: HookInput) => void
}
export function HookEditor(props: Props) {
  const { t } = useTranslation()
  const ep = props.endpoint
  const form = useForm({
    resolver: zodResolver(hookSchema(t, !!ep)),
    defaultValues: {
      name: ep?.name ?? '',
      url: '',
      enabled: ep?.enabled ?? true,
      errors: ep?.errors ?? false,
      topups: ep?.topups ?? false,
      channels: ep?.filters.channels?.join(', ') ?? '',
      models: ep?.filters.models?.join(', ') ?? '',
      codes: ep?.filters.status_codes?.join(', ') ?? '',
      providers: ep?.filters.providers ?? [],
    },
  })
  const showErrors = form.watch('errors')
  const showTopups = form.watch('topups')
  const labels = {
    enabled: t('Enabled'),
    errors: t('Request error logged'),
    topups: t('Online top-up succeeded'),
  }
  const filters = {
    channels: [t('Channel IDs'), '1, 2'],
    models: [t('Models'), 'model-a, model-b'],
    codes: [t('HTTP status codes'), '429, 503'],
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !props.busy) props.close()
      }}
      title={ep ? t('Edit webhook') : t('Add webhook')}
      description={
        ep
          ? t(
              'Changing the URL or top-up subscription cancels pending top-up deliveries. Error filters do not affect them.'
            )
          : t('Each matching event sends a signed HTTPS POST.')
      }
      footer={
        <>
          <Button variant='outline' disabled={props.busy} onClick={props.close}>
            {t('Cancel')}
          </Button>
          <Button form='hook-editor' type='submit' disabled={props.busy}>
            {t('Save')}
          </Button>
        </>
      }
    >
      {ep?.invalid_filters && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t(
              'Saved filters could not be read. Set them again before saving. Blank filters match all events.'
            )}
          </AlertDescription>
        </Alert>
      )}
      <Form {...form}>
        <form
          id='hook-editor'
          className='space-y-4'
          onSubmit={form.handleSubmit((v) =>
            props.save({
              name: v.name,
              url: v.url,
              enabled: v.enabled,
              errors: v.errors,
              topups: v.topups,
              version: ep?.version ?? 0,
              filters: {
                channels: v.errors ? splitValues(v.channels).map(Number) : [],
                models: v.errors ? splitValues(v.models) : [],
                status_codes: v.errors ? splitValues(v.codes).map(Number) : [],
                providers: v.topups ? v.providers : [],
              },
            })
          )}
        >
          {(['name', 'url'] as const).map((name) => (
            <FormField
              key={name}
              name={name}
              control={form.control}
              render={({ field }) => (
                <FormItem>
                  <FormLabel>
                    {name === 'name' ? t('Name') : t('Webhook URL')}
                  </FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      autoComplete='off'
                      maxLength={name === 'name' ? 128 : 2048}
                      placeholder={
                        name === 'url'
                          ? (ep?.host ?? 'https://example.com/hooks')
                          : undefined
                      }
                    />
                  </FormControl>
                  {name === 'url' && ep && (
                    <p className='text-muted-foreground text-xs'>
                      {t('Leave blank to keep the current URL')}
                    </p>
                  )}
                  <FormMessage />
                </FormItem>
              )}
            />
          ))}
          {(['enabled', 'errors', 'topups'] as const).map((name) => (
            <FormField
              key={name}
              name={name}
              control={form.control}
              render={({ field }) => (
                <FormItem>
                  <div className='flex items-center justify-between gap-3'>
                    <FormLabel>{labels[name]}</FormLabel>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </div>
                  <FormMessage />
                </FormItem>
              )}
            />
          ))}
          {showErrors && (
            <fieldset className='space-y-3 rounded-lg border p-3'>
              <legend className='px-1 text-sm font-medium'>
                {labels.errors}
              </legend>
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Includes failed attempts. Separate values with commas. Leave blank for all.'
                )}
              </p>
              {(['channels', 'models', 'codes'] as const).map((name) => (
                <FormField
                  key={name}
                  control={form.control}
                  name={name}
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{filters[name][0]}</FormLabel>
                      <FormControl>
                        <Input {...field} placeholder={filters[name][1]} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              ))}
            </fieldset>
          )}
          {showTopups && (
            <FormField
              name='providers'
              control={form.control}
              render={({ field }) => (
                <FormItem>
                  <FormLabel htmlFor='hook-providers'>
                    {t('Payment providers')}
                  </FormLabel>
                  <MultiSelect
                    id='hook-providers'
                    selected={field.value}
                    onChange={field.onChange}
                    options={providers}
                    placeholder={t('All')}
                  />
                  <FormMessage />
                </FormItem>
              )}
            />
          )}
        </form>
      </Form>
    </Dialog>
  )
}
