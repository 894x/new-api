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

import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { SeedanceMediaSection } from '../seedance-media-section'

const mutateAsync = vi.hoisted(() => vi.fn())
vi.mock('../../hooks/use-update-option', () => ({
  useUpdateOption: () => ({ mutateAsync }),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

it('saves the Seedance Base64 video size limit', async () => {
  const actions = document.createElement('div')
  document.body.append(actions)
  const view = render(
    <SettingsPageProvider actionsContainer={actions}>
      <SeedanceMediaSection seedanceVideoMaxMB={1024} />
    </SettingsPageProvider>
  )
  expect(screen.getAllByRole('spinbutton')).toHaveLength(2)
  const input = screen.getByRole('spinbutton', {
    name: 'Seedance Base64 video size limit (MB)',
  })
  fireEvent.change(input, { target: { value: '2048' } })
  mutateAsync.mockResolvedValueOnce({ success: true })
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() =>
    expect(mutateAsync).toHaveBeenCalledWith({
      key: 'asset_storage_setting.seedance_video_max_mb',
      value: '2048',
    })
  )
  view.unmount()
  actions.remove()
})

it('defaults the shared media directory capacity to 2 GB and saves a custom limit', async () => {
  const actions = document.createElement('div')
  document.body.append(actions)
  const view = render(
    <SettingsPageProvider actionsContainer={actions}>
      <SeedanceMediaSection seedanceVideoMaxMB={1024} />
    </SettingsPageProvider>
  )
  const input = screen.getByRole('spinbutton', {
    name: 'Local Seedance media storage limit (MB)',
  })
  expect(input).toHaveValue(2000)
  fireEvent.change(input, { target: { value: '4000' } })
  mutateAsync.mockResolvedValueOnce({ success: false })
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() =>
    expect(mutateAsync).toHaveBeenCalledWith({
      key: 'asset_storage_setting.seedance_media_max_mb',
      value: '4000',
    })
  )
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Save Changes' })).toBeEnabled()
  )
  expect(input).toHaveValue(4000)
  mutateAsync.mockResolvedValueOnce({ success: true })
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Save Changes' })).toBeDisabled()
  )
  expect(mutateAsync).toHaveBeenCalledTimes(2)
  view.rerender(
    <SettingsPageProvider actionsContainer={actions}>
      <SeedanceMediaSection
        seedanceVideoMaxMB={1024}
        seedanceMediaMaxMB={3000}
      />
    </SettingsPageProvider>
  )
  await waitFor(() => expect(input).toHaveValue(3000))
  view.unmount()
  actions.remove()
})
