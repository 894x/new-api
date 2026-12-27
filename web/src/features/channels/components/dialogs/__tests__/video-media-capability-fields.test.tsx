import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'

import { VideoDeliveryPreview } from '../video-media-capability-fields'

it('shows the original video delivery policy read-only, including explicit false, byte limits and model restrictions', () => {
  const operation = {
    mode: 'convert_media',
    path: 'messages.*.content.*.video_url',
    kind: 'video',
    target: 'auto',
    delivery: {
      kind: 'video',
      formats: {
        url: { supported: true, max_media_bytes: 524288000 },
        base64: { supported: false, max_media_bytes: 20971520 },
      },
      conversions: { url_to_base64: false, base64_to_url: true },
    },
    conditions: { upstream_model: 'upstream' },
  }
  render(<VideoDeliveryPreview operation={operation} />)
  expect(screen.getByText(/Migrated video delivery/)).toBeVisible()
  expect(
    JSON.parse(screen.getByLabelText('JSON preview').textContent ?? '')
  ).toEqual(operation)
  expect(screen.queryByRole('spinbutton')).toBeNull()
  expect(screen.queryByRole('combobox')).toBeNull()
})
