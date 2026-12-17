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
import { getRouteApi } from '@tanstack/react-router'

import { useStatus } from '@/hooks/use-status'

import { buildApiParams } from '../../lib/utils'
import { LogExportDialog } from '../log-export-dialog'
import { useLogsViewScope } from '../usage-logs-provider'

const route = getRouteApi('/_authenticated/usage-logs/$section')

export function ExportLogsDialog(props: { iconOnly?: boolean }) {
  const searchParams = route.useSearch()
  const { canManageScope, isAdminView } = useLogsViewScope()
  const { status } = useStatus()
  if (!canManageScope && status?.log_export_enabled === false) return null
  const scope = isAdminView ? 'all' : 'self'
  return (
    <LogExportDialog
      key={scope}
      iconOnly={props.iconOnly}
      scope={scope}
      maxDays={status?.log_max_range_days}
      params={buildApiParams({
        page: 1,
        pageSize: 1,
        searchParams,
        isAdmin: isAdminView,
      })}
    />
  )
}
