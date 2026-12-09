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
import type { GetLogsParams, LogExportRequest, LogExportView } from '../types'

export type { LogExportView } from '../types'

export interface LogExportField {
  key: string
  label: string
  upstreamOnly?: boolean
}

const LOG_EXPORT_FIELDS: LogExportField[] = [
  { key: 'created_at', label: 'Time' },
  { key: 'request_id', label: 'Request ID' },
  {
    key: 'upstream_request_id',
    label: 'Upstream Request ID',
    upstreamOnly: true,
  },
  { key: 'status', label: 'Status' },
  { key: 'user_id', label: 'User ID' },
  { key: 'username', label: 'Username' },
  { key: 'token_id', label: 'Token ID' },
  { key: 'token_name', label: 'Token Name' },
  { key: 'group', label: 'Group' },
  {
    key: 'channel_id',
    label: 'Channel ID',
    upstreamOnly: true,
  },
  {
    key: 'channel_name',
    label: 'Channel Name',
    upstreamOnly: true,
  },
  { key: 'model_name', label: 'Model Name' },
  {
    key: 'upstream_model_name',
    label: 'Upstream Model Name',
    upstreamOnly: true,
  },
  { key: 'input_tokens', label: 'Input Tokens' },
  {
    key: 'cached_input_tokens',
    label: 'Cached Input Tokens',
  },
  {
    key: 'cache_creation_tokens',
    label: 'Cache Creation Tokens',
  },
  {
    key: 'cache_creation_tokens_5m',
    label: 'Cache Creation Tokens (5m)',
  },
  {
    key: 'cache_creation_tokens_1h',
    label: 'Cache Creation Tokens (1h)',
  },
  { key: 'output_tokens', label: 'Output Tokens' },
  { key: 'model_price', label: 'Model Price' },
  { key: 'model_ratio', label: 'Model Ratio' },
  {
    key: 'completion_ratio',
    label: 'Completion Ratio',
  },
  { key: 'cache_ratio', label: 'Cache Ratio' },
  { key: 'group_ratio', label: 'Group Ratio' },
  { key: 'quota_per_unit', label: 'Quota per USD' },
  {
    key: 'original_amount_usd',
    label: 'Original Amount (USD)',
  },
  {
    key: 'actual_amount_cny',
    label: 'Actual Charge (CNY)',
  },
  {
    key: 'error_message',
    label: 'Error Message',
    upstreamOnly: true,
  },
]

const SELF_LOG_EXPORT_FIELDS: LogExportField[] = [
  { key: 'created_at', label: 'Time' },
  { key: 'request_id', label: 'Request ID' },
  { key: 'consumption_type', label: 'Consumption type' },
  { key: 'token_name', label: 'Token Name' },
  { key: 'model_name', label: 'Model Name' },
  { key: 'input_tokens', label: 'Input Tokens' },
  { key: 'cached_input_tokens', label: 'Cached Input Tokens' },
  { key: 'output_tokens', label: 'Output Tokens' },
  { key: 'charged_quota', label: 'Charged quota' },
  { key: 'actual_amount_cny', label: 'Actual Charge (CNY)' },
]

const DEFAULT_LOG_EXPORT_FIELDS: Record<LogExportView, string[]> = {
  self: SELF_LOG_EXPORT_FIELDS.map((field) => field.key),
  upstream: [
    'created_at',
    'upstream_request_id',
    'status',
    'channel_name',
    'model_name',
    'upstream_model_name',
    'input_tokens',
    'cached_input_tokens',
    'cache_creation_tokens',
    'cache_creation_tokens_5m',
    'cache_creation_tokens_1h',
    'output_tokens',
    'model_price',
    'completion_ratio',
    'cache_ratio',
    'actual_amount_cny',
    'error_message',
  ],
  downstream: [
    'created_at',
    'request_id',
    'status',
    'user_id',
    'username',
    'token_name',
    'group',
    'model_name',
    'input_tokens',
    'cached_input_tokens',
    'cache_creation_tokens',
    'cache_creation_tokens_5m',
    'cache_creation_tokens_1h',
    'output_tokens',
    'model_price',
    'completion_ratio',
    'cache_ratio',
    'group_ratio',
    'actual_amount_cny',
  ],
}

export function getLogExportFields(view: LogExportView): LogExportField[] {
  if (view === 'self') return SELF_LOG_EXPORT_FIELDS
  if (view === 'upstream') return LOG_EXPORT_FIELDS
  return LOG_EXPORT_FIELDS.filter((field) => !field.upstreamOnly)
}

export function getDefaultLogExportFields(view: LogExportView): string[] {
  return [...DEFAULT_LOG_EXPORT_FIELDS[view]]
}

export function buildLogExportRequest(
  view: LogExportView,
  fields: string[],
  params: GetLogsParams
): LogExportRequest {
  if (view === 'self') {
    const allowedFields = new Set(
      SELF_LOG_EXPORT_FIELDS.map((field) => field.key)
    )
    return {
      view,
      fields: fields.filter((field) => allowedFields.has(field)),
      start_timestamp: params.start_timestamp,
      end_timestamp: params.end_timestamp,
      model_name: params.model_name,
      token_name: params.token_name,
      request_id: params.request_id,
    }
  }
  const { p: _page, page_size: _pageSize, type: _type, ...filters } = params
  if (view === 'downstream') {
    const {
      channel: _channel,
      upstream_request_id: _upstreamRequestId,
      ...downstreamFilters
    } = filters
    return { view, fields, ...downstreamFilters }
  }
  return { view, fields, ...filters }
}
