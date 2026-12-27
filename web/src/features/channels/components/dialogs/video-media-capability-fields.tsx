import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'

import { ParameterPreview } from './parameter-editor'

export function VideoDeliveryPreview(props: {
  operation: Record<string, unknown>
}) {
  const { t } = useTranslation()
  return (
    <div className='min-w-0 space-y-3 p-4'>
      <Alert>
        <AlertTitle>{t('Migrated video delivery')}</AlertTitle>
        <AlertDescription>
          {t(
            'This rule preserves the original video formats, size limits and conversions. It is read-only in the visual editor.'
          )}
        </AlertDescription>
      </Alert>
      <ParameterPreview value={JSON.stringify(props.operation, null, 2)} />
    </div>
  )
}
