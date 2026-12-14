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
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { Search } from '@/components/search'
import { SearchProvider } from '@/context/search-provider'

const navigateMock = vi.fn()
const setThemeMock = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => navigateMock,
}))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}))

vi.mock('@/context/theme-provider', () => ({
  useTheme: () => ({
    theme: 'system',
    setTheme: setThemeMock,
  }),
}))

vi.mock('@/hooks/use-sidebar-view', () => ({
  useSidebarView: () => ({
    navGroups: [
      {
        id: 'main',
        title: 'Console',
        items: [{ title: 'Channels', url: '/channels' }],
      },
      {
        id: 'system-settings',
        title: 'System Settings',
        items: [
          {
            title: 'Site & Branding',
            items: [
              { title: 'System Notice', url: '/system-settings/site/notice' },
            ],
          },
        ],
      },
    ],
  }),
}))

function renderSearch() {
  return render(
    <SearchProvider>
      <Search />
    </SearchProvider>
  )
}

describe('Search searchable dropdown', () => {
  const originalGetAnimations = Element.prototype.getAnimations

  beforeEach(() => {
    navigateMock.mockReset()
    setThemeMock.mockReset()
    if (!Element.prototype.getAnimations) {
      Element.prototype.getAnimations = () => []
    }
  })

  afterEach(() => {
    cleanup()
    Element.prototype.getAnimations = originalGetAnimations
  })

  it('opens an anchored searchable dropdown on trigger click without a modal dialog', async () => {
    renderSearch()

    const trigger = screen.getByRole('button', { name: 'Search' })
    expect(trigger).toHaveAttribute('aria-expanded', 'false')

    fireEvent.click(trigger)

    await waitFor(() => {
      expect(trigger).toHaveAttribute('aria-expanded', 'true')
      expect(
        screen.getByPlaceholderText('Type a command or search...')
      ).toBeInTheDocument()
    })

    expect(
      document.querySelector('[data-slot="popover-content"]')
    ).not.toBeNull()
    expect(document.querySelector('[data-slot="dialog-content"]')).toBeNull()
    expect(screen.getByText('Channels')).toBeInTheDocument()
    expect(screen.getByText('System Settings')).toBeInTheDocument()
    // The default negative margins would extend the separator past the viewport.
    expect(
      document.querySelector('[data-slot="command-separator"]')
    ).toHaveClass('mx-0')
  })

  it('moves the highlighted result with the pointer and arrow keys', async () => {
    renderSearch()
    fireEvent.click(screen.getByRole('button', { name: 'Search' }))
    const input = await screen.findByRole('combobox')
    const notice = screen.getByRole('option', { name: /System Notice/ })

    fireEvent.pointerMove(notice)
    expect(screen.getByRole('option', { selected: true })).toBe(notice)
    expect(notice).toHaveClass('data-selected:bg-primary/20')

    fireEvent.keyDown(input, { key: 'ArrowDown' })
    const selected = screen.getByRole('option', { selected: true })
    expect(selected).toHaveAccessibleName('Light')
    expect(selected).toHaveClass('data-selected:bg-primary/20')
  })

  it('filters commands as the user types and shows empty state when unmatched', async () => {
    renderSearch()

    fireEvent.click(screen.getByRole('button', { name: 'Search' }))
    const input = await screen.findByPlaceholderText(
      'Type a command or search...'
    )

    fireEvent.change(input, { target: { value: 'Channels' } })
    expect(screen.getByText('Channels')).toBeInTheDocument()
    expect(screen.queryByText('System Notice')).not.toBeInTheDocument()

    fireEvent.change(input, { target: { value: 'nonexistent-entry-xyz' } })
    expect(screen.getByText('No results found.')).toBeInTheDocument()
  })

  it('finds settings by group title and opens the specific page', async () => {
    renderSearch()
    fireEvent.click(screen.getByRole('button', { name: 'Search' }))
    const input = await screen.findByPlaceholderText(
      'Type a command or search...'
    )
    fireEvent.change(input, { target: { value: 'System Settings' } })
    fireEvent.click(screen.getByText('System Notice'))
    expect(navigateMock).toHaveBeenCalledWith({
      to: '/system-settings/site/notice',
    })
  })

  it('toggles the dropdown with Cmd/Ctrl+K shortcut', async () => {
    renderSearch()

    const trigger = screen.getByRole('button', { name: 'Search' })

    fireEvent.keyDown(document, { key: 'k', metaKey: true })
    await waitFor(() => {
      expect(trigger).toHaveAttribute('aria-expanded', 'true')
    })

    fireEvent.keyDown(document, { key: 'k', ctrlKey: true })
    await waitFor(() => {
      expect(trigger).toHaveAttribute('aria-expanded', 'false')
    })
  })

  it('navigates and switches theme then closes the dropdown on item selection', async () => {
    renderSearch()

    const trigger = screen.getByRole('button', { name: 'Search' })
    fireEvent.click(trigger)
    await screen.findByPlaceholderText('Type a command or search...')

    fireEvent.click(screen.getByText('Channels'))
    expect(navigateMock).toHaveBeenCalledWith({ to: '/channels' })
    await waitFor(() => {
      expect(trigger).toHaveAttribute('aria-expanded', 'false')
    })

    fireEvent.click(trigger)
    await screen.findByPlaceholderText('Type a command or search...')

    fireEvent.click(screen.getByText('Dark'))
    expect(setThemeMock).toHaveBeenCalledWith('dark')
    await waitFor(() => {
      expect(trigger).toHaveAttribute('aria-expanded', 'false')
    })
  })
})
