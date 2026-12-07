import { useFormContext, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { SideDrawerSection } from '@/components/drawer-layout'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
} from '@/components/ui/form'
import { Switch } from '@/components/ui/switch'

import type { UserFormValues } from '../lib/user-form'

export function UserStreamUsage() {
  const { t } = useTranslation()
  const form = useFormContext<UserFormValues>()
  const merge = useWatch({
    control: form.control,
    name: 'stream_usage.merge_stream_usage_with_finish_reason',
  })

  if (!form.formState.defaultValues?.stream_usage) return null

  return (
    <SideDrawerSection>
      <FormField
        control={form.control}
        name='stream_usage.merge_stream_usage_with_finish_reason'
        render={({ field }) => (
          <FormItem className='flex items-start justify-between gap-3'>
            <div className='space-y-1'>
              <FormLabel>{t('Include usage with finish reason')}</FormLabel>
              <FormDescription>
                {t(
                  'Send usage with the ending event and a separate usage event in Chat Completions, Responses, and Messages streams.'
                )}
              </FormDescription>
            </div>
            <FormControl>
              <Switch
                ref={field.ref}
                checked={field.value ?? false}
                onCheckedChange={field.onChange}
              />
            </FormControl>
          </FormItem>
        )}
      />
      <FormField
        control={form.control}
        name='stream_usage.stream_usage_in_first_choice'
        render={({ field }) => (
          <FormItem className='flex items-start justify-between gap-3'>
            <div className='space-y-1'>
              <FormLabel>{t('Put usage inside the first choice')}</FormLabel>
              <FormDescription>
                {t(
                  'Place merged Chat Completions usage at choices[0].usage. Requires usage with the finish reason.'
                )}
              </FormDescription>
            </div>
            <FormControl>
              <Switch
                ref={field.ref}
                checked={field.value ?? false}
                disabled={!merge}
                onCheckedChange={field.onChange}
              />
            </FormControl>
          </FormItem>
        )}
      />
    </SideDrawerSection>
  )
}
