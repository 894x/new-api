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
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, expect, test, vi } from 'vitest'

import {
  CHANNEL_FORM_DEFAULT_VALUES,
  transformFormDataToCreatePayload,
  transformFormDataToUpdatePayload,
} from '@/features/channels/lib/channel-form'

import { ChannelMonitorConfigEditor } from '../channel-monitor-config'

afterEach(cleanup)

test('saved monitoring targets need an active probe opt-in and survive toggling monitoring', async () => {
  const changed = vi.fn()
  function Editor() {
    const [value, setValue] = useState(
      '{"targets":[{"model":"model-a","endpoint_type":"anthropic"}]}'
    )
    return (
      <ChannelMonitorConfigEditor
        value={value}
        models='model-a,model-b'
        onChange={(next) => {
          setValue(next)
          changed(next)
        }}
      />
    )
  }
  render(<Editor />)
  const toggle = screen.getByRole('switch', {
    name: 'Enable channel monitoring',
  })
  const probes = screen.getByRole('switch', { name: 'Active probes' })
  expect(toggle).toHaveAttribute('aria-checked', 'true')
  expect(probes).toHaveAttribute('aria-checked', 'false')
  expect(
    screen.queryByRole('button', { name: 'Add monitoring target' })
  ).not.toBeInTheDocument()

  probes.focus()
  await userEvent.keyboard('[Space]')
  expect(probes).toHaveAttribute('aria-checked', 'true')
  expect(
    screen.getByRole('button', { name: 'Add monitoring target' })
  ).toBeEnabled()
  await userEvent.click(toggle)
  expect(JSON.parse(changed.mock.lastCall?.[0] ?? '{}')).toEqual({
    enabled: false,
    active_probe_enabled: true,
    targets: [{ model: 'model-a', endpoint_type: 'anthropic' }],
  })
  expect(
    screen.queryByRole('button', { name: 'Add monitoring target' })
  ).not.toBeInTheDocument()
  await userEvent.click(toggle)
  expect(
    screen.getByRole('button', { name: 'Add monitoring target' })
  ).toBeEnabled()
  await userEvent.click(probes)
  expect(JSON.parse(changed.mock.lastCall?.[0] ?? '{}')).toEqual({
    enabled: true,
    active_probe_enabled: false,
    targets: [{ model: 'model-a', endpoint_type: 'anthropic' }],
  })
  expect(
    screen.queryByRole('button', { name: 'Add monitoring target' })
  ).not.toBeInTheDocument()
})

test('adding and removing monitoring targets emits the model and protocol configuration', async () => {
  const changed = vi.fn()
  function Editor() {
    const [value, setValue] = useState('')
    return (
      <ChannelMonitorConfigEditor
        value={value}
        models='model-a,model-b'
        onChange={(next) => {
          setValue(next)
          changed(next)
        }}
      />
    )
  }
  render(<Editor />)
  const probes = screen.getByRole('switch', { name: 'Active probes' })
  expect(probes).toHaveAttribute('aria-checked', 'false')
  await userEvent.click(probes)
  expect(JSON.parse(changed.mock.lastCall?.[0] ?? '{}')).toEqual({
    active_probe_enabled: true,
  })
  await userEvent.click(
    screen.getByRole('button', { name: 'Add monitoring target' })
  )
  expect(JSON.parse(changed.mock.lastCall?.[0] ?? '{}').targets).toEqual([
    { model: 'model-a', endpoint_type: '' },
  ])
  await userEvent.click(
    screen.getByRole('button', { name: 'Add monitoring target' })
  )
  expect(JSON.parse(changed.mock.lastCall?.[0] ?? '{}').targets).toEqual([
    { model: 'model-a', endpoint_type: '' },
    { model: 'model-b', endpoint_type: '' },
  ])
  await userEvent.click(
    screen.getByRole('button', { name: 'Remove monitoring target 1' })
  )
  expect(JSON.parse(changed.mock.lastCall?.[0] ?? '{}').targets).toEqual([
    { model: 'model-b', endpoint_type: '' },
  ])
})

test('channel create and update payloads preserve the active probe opt-in', () => {
  const configuration =
    '{"enabled":false,"active_probe_enabled":true,"targets":[{"model":"model-a","endpoint_type":"anthropic"}]}'
  const form = {
    ...CHANNEL_FORM_DEFAULT_VALUES,
    name: 'Example',
    models: 'model-a',
    monitor_config: configuration,
  }
  expect(transformFormDataToCreatePayload(form).channel.monitor_config).toBe(
    configuration
  )
  expect(transformFormDataToUpdatePayload(form, 24).monitor_config).toBe(
    configuration
  )
})

test('video probes stay off for mapped video models even with an old opt-in', async () => {
  const changed = vi.fn()
  render(
    <ChannelMonitorConfigEditor
      value='{"active_probe_enabled":true}'
      models='studio,viduq2'
      modelMapping='{"studio":"alias","alias":"doubao-seedance-2-0-260128"}'
      onChange={changed}
    />
  )
  const probes = screen.getByRole('switch', { name: 'Active probes' })
  expect(probes).toHaveAttribute('aria-disabled', 'true')
  await userEvent.click(probes)
  expect(changed).not.toHaveBeenCalled()
  expect(probes).toHaveAttribute('aria-checked', 'false')
  expect(
    screen.getByRole('switch', { name: 'Enable channel monitoring' })
  ).toHaveAttribute('aria-checked', 'true')
})

test('a mixed channel offers only non-video targets for probing', async () => {
  const changed = vi.fn()
  render(
    <ChannelMonitorConfigEditor
      value='{"active_probe_enabled":true}'
      models='sora-2,gpt-4o-mini'
      onChange={changed}
    />
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Add monitoring target' })
  )
  expect(JSON.parse(changed.mock.lastCall?.[0] ?? '{}').targets).toEqual([
    { model: 'gpt-4o-mini', endpoint_type: '' },
  ])
})

test('a channel without configured models cannot add an empty monitoring target', () => {
  render(
    <ChannelMonitorConfigEditor
      value='{"active_probe_enabled":true}'
      models=''
      onChange={vi.fn()}
    />
  )
  expect(
    screen.getByRole('button', { name: 'Add monitoring target' })
  ).toBeDisabled()
})
