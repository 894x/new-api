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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../select'

function Fixture(props: {
  onChange: (value: string | null) => void
  disabled?: boolean
}) {
  return (
    <Select
      defaultValue='one'
      name='provider'
      disabled={props.disabled}
      onValueChange={props.onChange}
    >
      <SelectTrigger aria-label='Provider'>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectGroup>
          <SelectItem value='one'>First</SelectItem>
          <SelectItem value='two'>
            <span>
              Cloud <strong>Search</strong>
            </span>
          </SelectItem>
          <SelectItem value='three' disabled>
            Unavailable
          </SelectItem>
        </SelectGroup>
      </SelectContent>
    </Select>
  )
}

describe('searchable select', () => {
  it('filters rich labels and confirms the matching value with the keyboard', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<Fixture onChange={onChange} />)
    const trigger = screen.getByRole('combobox', { name: 'Provider' })
    await user.tab()
    await user.keyboard('{Enter}')
    const input = await screen.findByRole('combobox', { name: 'Search...' })
    await waitFor(() => expect(input).toHaveFocus())
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('option', { name: 'First' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    await user.keyboard('  seARch ')
    expect(screen.getAllByRole('option')).toHaveLength(1)
    expect(onChange).not.toHaveBeenCalled()
    await user.keyboard('{Enter}')
    expect(onChange).toHaveBeenCalledWith('two', expect.anything())
    expect(trigger).toHaveTextContent('Cloud Search')
    await waitFor(() => expect(trigger).toHaveFocus())
  })

  it('matches values, keeps disabled choices inactive and resets the query after Escape', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<Fixture onChange={onChange} />)
    const trigger = screen.getByRole('combobox', { name: 'Provider' })
    await user.click(trigger)
    const input = await screen.findByRole('combobox', { name: 'Search...' })
    await user.type(input, 'THREE')
    expect(screen.getAllByRole('option')).toHaveLength(1)
    expect(screen.getByRole('option', { name: 'Unavailable' })).toHaveAttribute(
      'aria-disabled',
      'true'
    )
    await user.keyboard('{Enter}')
    expect(onChange).not.toHaveBeenCalled()
    await user.type(input, 'x')
    expect(screen.getByRole('status')).toHaveTextContent('No results found')
    await user.keyboard('{Enter}')
    expect(input).toHaveFocus()
    expect(onChange).not.toHaveBeenCalled()
    await user.keyboard('{Escape}')
    await waitFor(() => expect(trigger).toHaveFocus())
    expect(trigger).toHaveTextContent('First')
    await user.click(trigger)
    expect(
      await screen.findByRole('combobox', { name: 'Search...' })
    ).toHaveValue('')
    expect(screen.getAllByRole('option')).toHaveLength(3)
  })

  it('keeps the query while options load and submits only the selected value', async () => {
    const user = userEvent.setup()
    const field = (loaded: boolean) => (
      <form aria-label='Filters'>
        <Select name='group' defaultValue=''>
          <SelectTrigger aria-label='Group'>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value=''>全部</SelectItem>
            {loaded && <SelectItem value='premium'>高级用户</SelectItem>}
          </SelectContent>
        </Select>
      </form>
    )
    const view = render(field(false))
    const trigger = screen.getByRole('combobox', { name: 'Group' })
    const form = screen.getByRole<HTMLFormElement>('form')
    await user.click(trigger)
    const input = await screen.findByRole('combobox', { name: 'Search...' })
    await user.type(input, '高级')
    expect(screen.getByRole('status')).toHaveTextContent('No results found')
    expect(new FormData(form).get('group')).toBe('')
    view.rerender(field(true))
    expect(input).toHaveValue('高级')
    await user.click(await screen.findByRole('option', { name: '高级用户' }))
    expect(new FormData(form).get('group')).toBe('premium')
    expect(trigger).toHaveTextContent('高级用户')
  })

  it('lets the keyboard pass a disabled result without selecting it', async () => {
    const user = userEvent.setup()
    const change = vi.fn()
    render(
      <Select onValueChange={change}>
        <SelectTrigger aria-label='Model'>
          <SelectValue placeholder='Choose' />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value='a'>Model A</SelectItem>
          <SelectItem value='b' disabled>
            Model B
          </SelectItem>
          <SelectItem value='c'>Model C</SelectItem>
        </SelectContent>
      </Select>
    )
    const trigger = screen.getByRole('combobox', { name: 'Model' })
    await user.click(trigger)
    await user.keyboard('model{ArrowDown}{Enter}')
    expect(change).not.toHaveBeenCalled()
    await user.keyboard('{ArrowDown}{Enter}')
    expect(change).toHaveBeenCalledWith('c', expect.anything())
    expect(trigger).toHaveTextContent('Model C')
  })

  it('does not open when disabled', async () => {
    render(<Fixture disabled onChange={vi.fn()} />)
    const trigger = screen.getByRole('combobox', { name: 'Provider' })
    await userEvent.click(trigger)
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
  })
})
