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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, within } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { PublicHeader } from '../components/public-header'
import { PublicLayout } from '../components/public-layout'
import type { TopNavLink } from '../types'

let mockPathname = '/'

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

  it('expands the scrolled pill container to fit all nav links instead of clamping to 54rem', () => {
    const { container } = renderHeader()

    act(() => {
      Object.defineProperty(window, 'scrollY', {
        configurable: true,
        value: 160,
      })
      window.dispatchEvent(new Event('scroll'))
    })

    const header = container.querySelector('header')
    const pillWrapper = header?.firstElementChild
    expect(pillWrapper?.className).toContain('w-full')
    expect(pillWrapper?.className).toContain('1160px')
    expect(pillWrapper?.className).not.toContain('w-fit')
    expect(pillWrapper?.className).not.toContain('max-w-[54rem]')
    expect(pillWrapper?.className).not.toContain('max-w-[52rem]')
  })

  it('defaults to Studio variant and highlights parent nav link on nested sub-routes', () => {
    mockPathname = '/pricing/gpt-4o'
    try {
      renderHeader()
      const header = screen.getByRole('banner')
      const pricingLink = within(header).getByRole('link', {
        name: 'Model Square',
      })
      expect(pricingLink.className).toContain('bg-[var(--studio-surface-control)]')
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

    expect(container.firstElementChild?.className).toContain('studio-home-shell')
    expect(screen.getByText('Studio page content')).toBeVisible()
    expect(screen.getByRole('contentinfo')).toBeVisible()
  })
})
