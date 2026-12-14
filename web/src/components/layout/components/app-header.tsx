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
import { ConfigDrawer } from '@/components/config-drawer'
import { LanguageSwitcher } from '@/components/language-switcher'
import { NotificationPopover } from '@/components/notification-popover'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import { useSidebar } from '@/components/ui/sidebar'
import { useLayout } from '@/context/layout-provider'
import { SystemUpdateAction } from '@/features/system-update/system-update-action'
import { useNotifications } from '@/hooks/use-notifications'
import { useTopNavLinks } from '@/hooks/use-top-nav-links'

import { defaultTopNavLinks } from '../config/top-nav.config'
import type { TopNavLink } from '../types'
import { FriendLinks } from './friend-links'
import { Header } from './header'
import { SystemBrand } from './system-brand'
import { TopNav } from './top-nav'

/**
 * General application Header component
 * Integrates navigation bar, search, configuration and profile functions
 *
 * @example
 * // Basic usage
 * <AppHeader />
 *
 * @example
 * // Custom navigation links
 * <AppHeader navLinks={customLinks} />
 *
 * @example
 * // Hide navigation bar and search box
 * <AppHeader showTopNav={false} showSearch={false} />
 *
 * @example
 * // Fully customize left and right content
 * <AppHeader
 *   leftContent={<CustomLeft />}
 *   rightContent={<CustomRight />}
 * />
 */
type AppHeaderProps = {
  /**
   * Custom navigation links, uses default global navigation or dynamically generated from backend if not provided
   */
  navLinks?: TopNavLink[]
  /**
   * Whether to show top navigation bar
   * @default true
   */
  showTopNav?: boolean
  /**
   * Left content, overrides TopNav if provided
   */
  leftContent?: React.ReactNode
  /**
   * Whether to show search box
   * @default true
   */
  showSearch?: boolean
  /**
   * Custom right content, overrides default right content if provided
   */
  rightContent?: React.ReactNode
  /**
   * Whether to show notification button
   * @default true
   */
  showNotifications?: boolean
  /**
   * Whether to show config drawer
   * @default true
   */
  showConfigDrawer?: boolean
  /**
   * Whether to show profile dropdown
   * @default true
   */
  showProfileDropdown?: boolean
}

export function AppHeader(props: AppHeaderProps) {
  const navLinks = props.navLinks ?? defaultTopNavLinks
  const showTopNav = props.showTopNav ?? true
  const showSearch = props.showSearch ?? true
  const showNotifications = props.showNotifications ?? true
  const showConfigDrawer = props.showConfigDrawer ?? true
  const showProfileDropdown = props.showProfileDropdown ?? true

  // Prioritize dynamically generated links from backend
  const dynamicLinks = useTopNavLinks()
  const links = dynamicLinks.length > 0 ? dynamicLinks : navLinks

  // Notifications hook
  const notifications = useNotifications()
  const { isMobile, state } = useSidebar()
  const { collapsible } = useLayout()

  // Sidebar footer hosts ProfileDropdown on desktop when sidebar is visible;
  // surface it in the utility bar on mobile or when offcanvas-collapsed.
  const showHeaderProfile =
    showProfileDropdown &&
    (isMobile || (collapsible === 'offcanvas' && state === 'collapsed'))

  return (
    <Header>
      <div className='@container/system-brand flex min-w-0 items-center gap-1 md:hidden'>
        <SystemBrand variant='inline' />
      </div>

      {showSearch && (
        <Search className='w-8 flex-none [&>span]:hidden sm:w-52 sm:[&>span]:inline lg:w-64' />
      )}

      {props.leftContent ? (
        <div className='ms-1 flex items-center'>{props.leftContent}</div>
      ) : null}

      {props.rightContent ?? (
        <div className='ms-auto flex shrink-0 items-center gap-2'>
          <div className='@container/system-brand hidden sm:flex sm:items-center'>
            <SystemUpdateAction presentation='version' />
          </div>
          <div
            data-slot='console-header-dock'
            className='inline-flex items-center gap-0.5 rounded-full bg-[var(--console-surface)] p-1 shadow-[var(--console-pill-active-shadow)] max-[23rem]:has-[[data-slot=friend-links]]:[&_button]:max-w-7'
          >
            {showTopNav && links.length > 0 && (
              <>
                <TopNav links={links} />
                <span
                  aria-hidden='true'
                  className='mx-1 hidden h-4 w-px rounded-full bg-[var(--console-row-hairline)] lg:block'
                />
              </>
            )}
            {showNotifications && (
              <NotificationPopover
                open={notifications.popoverOpen}
                onOpenChange={notifications.setPopoverOpen}
                unreadCount={notifications.unreadCount}
                activeTab={notifications.activeTab}
                onTabChange={notifications.setActiveTab}
                notice={notifications.notice}
                announcements={notifications.announcements}
                loading={notifications.loading}
              />
            )}
            {showTopNav && <FriendLinks />}
            <LanguageSwitcher />
            <ThemeSwitch />
            {showConfigDrawer && <ConfigDrawer />}
            {showHeaderProfile && <ProfileDropdown />}
          </div>
        </div>
      )}
    </Header>
  )
}
