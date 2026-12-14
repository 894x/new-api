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
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { LanguageSwitcher } from '@/components/language-switcher'
import { Footer } from '@/components/layout/components/footer'
import { HeaderLogo } from '@/components/layout/components/header-logo'
import { ThemeSwitch } from '@/components/theme-switch'
import { Skeleton } from '@/components/ui/skeleton'
import { useSystemConfig } from '@/hooks/use-system-config'

type AuthLayoutProps = {
  children: React.ReactNode
}

export function AuthLayout(props: AuthLayoutProps) {
  const { t } = useTranslation()
  const { systemName, logo, loading, logoLoaded } = useSystemConfig()

  return (
    <div className='studio-home-shell relative flex min-h-svh flex-col overflow-x-clip'>
      <header className='relative z-10 w-full'>
        <div className='studio-header-nav flex h-16 items-center justify-between gap-3'>
          <Link
            to='/'
            className='group flex min-w-0 items-center gap-2.5 transition-opacity hover:opacity-90'
          >
            <div className='flex size-7 shrink-0 items-center justify-center transition-all duration-300 ease-[cubic-bezier(0.3,1.45,0.5,1)] group-hover:scale-110 group-hover:-rotate-6'>
              {loading ? (
                <Skeleton className='size-full rounded-lg' />
              ) : (
                <HeaderLogo
                  src={logo}
                  loading={loading}
                  logoLoaded={logoLoaded}
                  className='size-full rounded-lg object-contain'
                />
              )}
            </div>
            {loading ? (
              <Skeleton className='h-5 w-24 rounded-md' />
            ) : (
              <span className='truncate text-[17px] font-bold tracking-[-0.03em] text-[var(--studio-foreground)]'>
                {systemName || t('Logo')}
              </span>
            )}
          </Link>

          <div className='flex shrink-0 items-center gap-1'>
            <LanguageSwitcher />
            <ThemeSwitch />
          </div>
        </div>
      </header>

      <main className='relative z-10 flex flex-1 items-center justify-center px-4 py-8 sm:py-12'>
        <div className='studio-glass-panel studio-motion-enter w-full max-w-[448px] rounded-[22px] p-6 sm:p-8'>
          {props.children}
        </div>
      </main>

      <Footer variant='studio' />
    </div>
  )
}
