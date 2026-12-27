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
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'

import { AuthenticatedLayout } from '../components/authenticated-layout'
import { SectionPageLayout } from '../components/section-page-layout'
import type { TopNavLink } from '../types'

const SAMPLE_LINKS: TopNavLink[] = [
  { title: 'Home', href: '/' },
  { title: 'Console', href: '/dashboard' },
  { title: 'Model Square', href: '/pricing' },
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
  useLocation: (opts?: {
    select?: (location: { pathname: string; href: string }) => unknown
  }) => {
    const loc = { pathname: '/dashboard', href: '/dashboard' }
    return opts?.select ? opts.select(loc) : loc
  },
  useNavigate: () => vi.fn(),
}))

vi.mock('@/hooks/use-top-nav-links', () => ({
  useTopNavLinks: () => SAMPLE_LINKS,
}))

vi.mock('@/hooks/use-sidebar-view', () => ({
  useSidebarView: () => ({
    key: 'root',
    view: null,
    navGroups: [
      {
        id: 'main',
        title: 'Workspace',
        items: [{ title: 'Dashboard', url: '/dashboard' }],
      },
    ],
  }),
}))

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({
    status: {
      system_name: 'New API',
      version: 'v1.0.0',
      friend_links: [
        {
          tooltip: 'Alpha',
          url: 'https://a.example',
          icon_url: 'https://a.example/i.png',
        },
        {
          tooltip: 'Beta',
          url: 'https://b.example',
          icon_url: 'https://b.example/i.png',
        },
      ],
    },
    loading: false,
  }),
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

vi.mock('@/hooks/use-sidebar-config', () => ({
  useIsSidebarModuleVisible: () => true,
}))

const session = vi.hoisted(() => ({ signedIn: true }))

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (selector?: (state: unknown) => unknown) => {
    const state = {
      auth: {
        user: session.signedIn
          ? {
              id: 1,
              username: 'root_admin',
              display_name: 'Root Admin',
              role: 100,
              group: 'default',
            }
          : null,
        accessToken: 'token',
      },
    }
    return selector ? selector(state) : state
  },
}))

vi.mock('@/features/system-update/use-system-update', () => ({
  useSystemUpdate: () => ({ currentVersion: 'v1.0.0', online: true }),
}))

vi.mock('@/components/language-switcher', () => ({
  LanguageSwitcher: () => <button type='button'>Lang</button>,
}))

vi.mock('@/components/theme-switch', () => ({
  ThemeSwitch: () => <button type='button'>Theme</button>,
}))

vi.mock('@/components/config-drawer', () => ({
  ConfigDrawer: () => <button type='button'>Config</button>,
}))

vi.mock('@/components/notification-popover', () => ({
  NotificationPopover: () => <button type='button'>Notifications</button>,
}))

function renderWithProviders(ui: ReactNode) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(ui, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  })
}

describe('AuthenticatedLayout borderless tonal shell', () => {
  it('unmounts the console and its queries when the session ends', () => {
    const page = <AuthenticatedLayout>Private page</AuthenticatedLayout>
    const { rerender } = renderWithProviders(page)
    expect(screen.getByText('Private page')).toBeVisible()
    try {
      session.signedIn = false
      rerender(<AuthenticatedLayout>Private page</AuthenticatedLayout>)
      expect(screen.queryByText('Private page')).not.toBeInTheDocument()
      expect(screen.queryByRole('banner')).not.toBeInTheDocument()
    } finally {
      session.signedIn = true
    }
  })

  it('collapses friend links before the language switcher on narrow screens', async () => {
    const user = userEvent.setup()
    renderWithProviders(<AuthenticatedLayout>Body</AuthenticatedLayout>)
    const header = within(screen.getByRole('banner'))
    const menu = header.getByRole('button', { name: 'Friend links' })
    expect(header.getByRole('link', { name: 'About' })).toAppearBefore(menu)
    expect(menu).toAppearBefore(header.getByRole('button', { name: 'Lang' }))
    await user.click(menu)
    expect(
      await screen.findByRole('menuitem', { name: 'Alpha' })
    ).toHaveAttribute('href', 'https://a.example')
    expect(screen.getByRole('menuitem', { name: 'Beta' })).toHaveAttribute(
      'href',
      'https://b.example'
    )
  })

  it('mounts borderless console shell with full-height sidebar and nested header inside SidebarInset', () => {
    const { container } = renderWithProviders(
      <AuthenticatedLayout>
        <SectionPageLayout>
          <SectionPageLayout.Title>Channels</SectionPageLayout.Title>
          <SectionPageLayout.Content>
            <div>Channel Content</div>
          </SectionPageLayout.Content>
        </SectionPageLayout>
      </AuthenticatedLayout>
    )

    const shell = container.querySelector('[data-console-shell="borderless"]')
    expect(shell).not.toBeNull()
    expect(
      (shell as HTMLElement).style.getPropertyValue('--app-header-height')
    ).toBe('0px')

    const sidebar = container.querySelector('[data-slot="sidebar"]')
    const inset = container.querySelector('[data-slot="sidebar-inset"]')
    expect(sidebar).not.toBeNull()
    expect(inset).not.toBeNull()

    // Header lives inside SidebarInset (right column), not spanning above the sidebar
    const header = inset?.querySelector('header')
    expect(header).not.toBeNull()

    // Sidebar footer hosts the user profile account card on desktop
    const sidebarFooter = container.querySelector(
      '[data-slot="sidebar-footer"]'
    )
    expect(sidebarFooter).not.toBeNull()
    expect(
      within(sidebarFooter as HTMLElement).getByRole('button', {
        name: 'Root Admin',
      })
    ).toBeInTheDocument()
  })

  it('gives the admin version button its own space before Home in the header dock', () => {
    const { container } = renderWithProviders(
      <AuthenticatedLayout>
        <div>Body</div>
      </AuthenticatedLayout>
    )

    const dock = container.querySelector('[data-slot="console-header-dock"]')
    const version = screen.getByRole('button', { name: /System updates/ })
    const home = screen.getByRole('link', { name: 'Home' })
    expect(dock).toContainElement(version)
    expect(version).toAppearBefore(home)
    expect(version).toHaveClass('size-8', 'shrink-0')
    expect(version.parentElement).toHaveClass('hidden', 'sm:contents')
  })

  it('limits the sidebar and mobile logo animations to the logo hit area', () => {
    renderWithProviders(<AuthenticatedLayout>Body</AuthenticatedLayout>)

    const brands = screen.getAllByRole('link', { name: 'Go to home' })
    expect(brands).toHaveLength(2)
    for (const brand of brands) {
      const logo = within(brand).getByRole('img', { name: 'Logo' })
      const target = logo.parentElement
      expect(target).not.toContainElement(within(brand).getByText('New API'))
      expect(target).toHaveClass(
        'motion-safe:hover:scale-110',
        'motion-safe:hover:-rotate-6'
      )
      expect(target?.className).toContain('hover:drop-shadow-')
      expect(target?.className).not.toContain('group-hover')
    }
  })

  it('reserves space for the mobile logo beside the compact search button', () => {
    renderWithProviders(<AuthenticatedLayout>Body</AuthenticatedLayout>)

    const header = within(screen.getByRole('banner'))
    const brand = header.getByRole('link', { name: 'Go to home' })
    expect(brand.parentElement).toHaveClass('min-w-8', 'md:hidden')
    expect(within(brand).getByText('New API')).toHaveClass(
      'hidden',
      'sm:inline'
    )
    expect(header.getByRole('button', { name: 'Search' })).toHaveClass(
      'w-8',
      'flex-none'
    )
  })

  it('sizes the mobile menu to the longest link within the available width', async () => {
    const user = userEvent.setup()
    renderWithProviders(<AuthenticatedLayout>Body</AuthenticatedLayout>)

    await user.click(screen.getByRole('button', { name: 'Open menu' }))
    const menu = await screen.findByRole('menu')
    expect(within(menu).getByText('Token Cost Calculator')).toBeVisible()
    expect(menu).toHaveClass('w-max', 'max-w-(--available-width)')
  })

  it('renders Studio nav icons inside the floating console header dock', () => {
    const { container } = renderWithProviders(
      <AuthenticatedLayout>
        <div>Body</div>
      </AuthenticatedLayout>
    )

    const dock = container.querySelector('[data-slot="console-header-dock"]')
    expect(dock).not.toBeNull()

    for (const link of SAMPLE_LINKS) {
      const anchor = within(dock as HTMLElement).getByRole('link', {
        name: link.title,
      })
      expect(anchor).toBeInTheDocument()
      expect(anchor.querySelector('svg')).not.toBeNull()
      expect(within(anchor).queryByText(link.title)).not.toBeInTheDocument()
    }

    expect(screen.getByRole('button', { name: 'Theme' })).toBeInTheDocument()
  })
})
