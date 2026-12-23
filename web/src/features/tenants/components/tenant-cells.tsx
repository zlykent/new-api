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
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatNumber } from '@/lib/format'

import { TENANT_STATUS_CONFIG } from '../constants'

export function TenantStatusCell(props: { status: number }) {
  const { t } = useTranslation()
  const config = TENANT_STATUS_CONFIG[props.status]
  if (!config) return null
  return (
    <StatusBadge
      label={t(config.label)}
      variant={config.variant}
      copyable={false}
      className='-ml-1.5'
    />
  )
}

export function TenantBudgetCell(props: { spend: number; maxBudget: number }) {
  const { t } = useTranslation()
  return (
    <div className='flex min-w-[140px] flex-col text-sm'>
      <span className='font-medium tabular-nums'>
        {formatQuotaWithCurrency(props.spend, { abbreviate: false })}
      </span>
      <span className='text-muted-foreground text-xs tabular-nums'>
        {props.maxBudget < 0
          ? t('Unlimited')
          : formatQuotaWithCurrency(props.maxBudget, { abbreviate: false })}
      </span>
    </div>
  )
}

export function TenantQuotaCell(props: { quota?: number; quotaOut?: number }) {
  const { t } = useTranslation()
  return (
    <div className='flex min-w-[140px] flex-col text-sm'>
      <span className='font-medium tabular-nums'>
        {formatQuotaWithCurrency(props.quota ?? 0, { abbreviate: false })}
      </span>
      <span className='text-muted-foreground text-xs tabular-nums'>
        {t('Allocated: {{amount}}', {
          amount: formatQuotaWithCurrency(props.quotaOut ?? 0, {
            abbreviate: false,
          }),
        })}
      </span>
    </div>
  )
}

export function TenantRateLimitCell(props: { value: number }) {
  if (!props.value) {
    return <span className='text-muted-foreground text-sm'>-</span>
  }
  return (
    <span className='text-sm tabular-nums'>{formatNumber(props.value)}</span>
  )
}
