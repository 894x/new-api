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
import { readFileSync } from 'node:fs'

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { assert, describe, expect, it, vi } from 'vitest'

import { PublicHeader } from '../components/public-header'
import { PublicLayout } from '../components/public-layout'
import type { TopNavLink } from '../types'

let mockPathname = '/'
let friendLinks: unknown = []

const SAMPLE_LINKS: TopNavLink[] = [
  { title: 'Home', href: '/' },
  { title: 'Console', href: '/dashboard' },
  { title: 'Model Square', href: '/pricing' },
  { title: 'Model Docs', href: '/model-docs' },
  { title: 'Rankings', href: '/rankings' },
  { title: 'Token Cost Calculator', href: '/token-cost' },
  { title: 'Docs', href: 'https://docs.newapi.pro', external: true },
  { title: 'About', href: '/about' },
]

vi.mock('@tanstack/react-router', () => ({
  Link: (props: {
    to: string
    children: ReactNode
    className?: string
    'aria-label'?: string
  }) => (
    <a
      href={props.to}
      className={props.className}
      aria-label={props['aria-label']}
    >
      {props.children}
    </a>
  ),
  useNavigate: () => vi.fn(),
  useRouterState: () => ({ location: { pathname: mockPathname } }),
}))

vi.mock('@/hooks/use-top-nav-links', () => ({
  useTopNavLinks: () => SAMPLE_LINKS,
}))

vi.mock('@/hooks/use-system-config', () => ({
  useSystemConfig: () => ({
    systemName: 'New API',
    logo: '/logo.svg',
    loading: false,
    logoLoaded: true,
  }),
}))

vi.mock('@/hooks/use-notifications', () => ({
  useNotifications: () => ({
    popoverOpen: false,
    setPopoverOpen: vi.fn(),
    unreadCount: 0,
    activeTab: 'notice',
    setActiveTab: vi.fn(),
    notice: '',
    announcements: [],
    loading: false,
  }),
}))

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: () => ({ auth: { user: null } }),
}))

vi.mock('@/features/system-update/system-update-action', () => ({
  SystemUpdateAction: () => null,
}))

vi.mock('@/components/language-switcher', () => ({
  LanguageSwitcher: () => <button type='button'>Lang</button>,
}))

vi.mock('@/components/theme-switch', () => ({
  ThemeSwitch: () => <button type='button'>Theme</button>,
}))

vi.mock('@/components/notification-popover', () => ({
  NotificationPopover: () => <button type='button'>Bell</button>,
}))

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({
    status: {
      user_agreement_enabled: false,
      privacy_policy_enabled: false,
      friend_links: friendLinks,
    },
    loading: false,
    error: null,
  }),
}))

function renderHeader(variant?: 'default' | 'studio') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <PublicHeader variant={variant} />
    </QueryClientProvider>
  )
}

describe('PublicHeader studio navigation', () => {
  it('triggers the logo animation on the image area only, excluding the site name', () => {
    renderHeader()
    const header = within(screen.getByRole('banner'))
    const target = header.getByRole('img', { name: 'logo' }).parentElement
    expect(target).not.toContainElement(header.getByText('New API'))
    expect(target).toHaveClass(
      'motion-safe:hover:scale-110',
      'motion-safe:hover:-rotate-6'
    )
    expect(target?.className).not.toContain('group-hover')
  })

  it('places ordered friend links between About and language and keeps overflow keyboard accessible', async () => {
    const user = userEvent.setup()
    const media = window.matchMedia
    vi.stubGlobal('matchMedia', (query: string) => ({
      ...media(query),
      matches: query.includes('min-width') || media(query).matches,
    }))
    friendLinks = ['First', 'Second', 'Third', 'Fourth'].map((tooltip) => ({
      tooltip,
      url: `https://example.com/${tooltip}`,
      icon_url: 'https://example.com/icon.png',
    }))
    try {
      renderHeader()
      const header = within(screen.getByRole('banner'))
      const first = header.getByRole('link', { name: 'First' })
      expect(header.getByRole('link', { name: 'About' })).toAppearBefore(first)
      expect(first).toAppearBefore(
        header.getAllByRole('button', { name: 'Lang' })[0]
      )
      expect(first).toHaveAttribute('href', 'https://example.com/First')
      expect(first).toHaveAttribute('rel', 'noopener noreferrer')
      expect(first).toHaveAttribute('target', '_blank')
      expect(header.queryByRole('link', { name: 'Third' })).toBeNull()
      const trigger = header.getByRole('button', { name: 'More friend links' })
      trigger.focus()
      await user.keyboard('{Enter}')
      const menu = within(await screen.findByRole('menu'))
      expect(menu.getByRole('menuitem', { name: 'Third' })).toHaveAttribute(
        'href',
        'https://example.com/Third'
      )
      expect(menu.getByText('Third')).toAppearBefore(menu.getByText('Fourth'))
      await user.keyboard('{Escape}')
      expect(trigger).toHaveFocus()
    } finally {
      friendLinks = []
      vi.unstubAllGlobals()
    }
  })

  it('hides empty or unsafe cached links', () => {
    const empty = renderHeader()
    expect(screen.queryByRole('group', { name: 'Friend links' })).toBeNull()
    empty.unmount()
    friendLinks = [
      {
        tooltip: 'Bad',
        url: 'javascript:alert(1)',
        icon_url: 'https://example.com/a.png',
      },
    ]
    try {
      renderHeader()
      expect(screen.queryByRole('group', { name: 'Friend links' })).toBeNull()
    } finally {
      friendLinks = []
    }
  })

  it('renders a hand-drawn svg icon inside every desktop nav link without truncating text', () => {
    renderHeader()
    const header = screen.getByRole('banner')

    for (const link of SAMPLE_LINKS) {
      const desktopLink = within(header).getByRole('link', { name: link.title })
      expect(desktopLink.querySelector('svg')).not.toBeNull()
      expect(desktopLink.className).toContain('whitespace-nowrap')
      expect(desktopLink.className).not.toContain('truncate')
    }
  })

  it('keeps the full-width header capped when scrolling down and back to the top', () => {
    const sheet = document.createElement('style')
    sheet.textContent = readFileSync('src/styles/studio-home.css', 'utf8')
    document.head.append(sheet)
    try {
      renderHeader()
      const wrapper = screen.getByRole('banner').firstElementChild
      assert.isNotNull(wrapper)
      act(() => {
        vi.stubGlobal('scrollY', 160)
        window.dispatchEvent(new Event('scroll'))
      })
      expect(wrapper).toHaveClass('w-full')
      expect(wrapper.className).toContain('1160px')

      act(() => {
        vi.stubGlobal('scrollY', 0)
        window.dispatchEvent(new Event('scroll'))
      })
      // Dropping max-width mid-transition briefly expands the nav to the viewport.
      const style = getComputedStyle(wrapper)
      expect(style.maxWidth).toContain('1180px')
      expect(style.width).toBe('100%')
    } finally {
      sheet.remove()
      vi.unstubAllGlobals()
    }
  })

  it('defaults to Studio variant and highlights parent nav link on nested sub-routes', () => {
    mockPathname = '/pricing/gpt-4o'
    try {
      renderHeader()
      const header = screen.getByRole('banner')
      const pricingLink = within(header).getByRole('link', {
        name: 'Model Square',
      })
      expect(pricingLink.className).toContain(
        'bg-[var(--studio-surface-control)]'
      )
    } finally {
      mockPathname = '/'
    }
  })

  it('uses Studio shell by default in PublicLayout and renders Studio footer when requested', () => {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const { container } = render(
      <QueryClientProvider client={queryClient}>
        <PublicLayout showFooter>
          <div>Studio page content</div>
        </PublicLayout>
      </QueryClientProvider>
    )

    expect(container.firstElementChild?.className).toContain(
      'studio-home-shell'
    )
    expect(screen.getByText('Studio page content')).toBeVisible()
    expect(screen.getByRole('contentinfo')).toBeVisible()
  })
})
