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
import type { TFunction } from 'i18next'
import {
  Building2,
  FolderKanban,
  type LucideIcon,
  Users,
  WalletCards,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { IconBadge, type IconBadgeTone } from '@/components/ui/icon-badge'
import { Skeleton } from '@/components/ui/skeleton'
import { TitledCard } from '@/components/ui/titled-card'
import { formatQuotaWithCurrency } from '@/lib/currency'

import type { UserTenantQuota } from '../types'

type TenantQuotaScopeGroup = {
  scope: string
  labelKey: string
  icon: LucideIcon
  tone: IconBadgeTone
}

const TENANT_QUOTA_SCOPE_GROUPS: TenantQuotaScopeGroup[] = [
  {
    scope: 'organization',
    labelKey: 'Organization',
    icon: Building2,
    tone: 'chart-4',
  },
  { scope: 'team', labelKey: 'Teams', icon: Users, tone: 'chart-1' },
  {
    scope: 'project',
    labelKey: 'Projects',
    icon: FolderKanban,
    tone: 'chart-2',
  },
]

interface TenantQuotasCardProps {
  quotas: UserTenantQuota[]
  loading: boolean
}

// 多团队、多项目场景下用父级组织/团队名称区分同名资源。
function getTenantQuotaContextLabel(
  entry: UserTenantQuota,
  t: TFunction
): string {
  const organizationName =
    entry.organization_display_name?.trim() ||
    entry.organization_name?.trim() ||
    ''
  if (entry.scope === 'team') {
    return organizationName
      ? t('Organization: {{name}}', { name: organizationName })
      : ''
  }
  if (entry.scope !== 'project') return ''
  const teamName =
    entry.team_display_name?.trim() || entry.team_name?.trim() || ''
  return [
    teamName ? t('Team: {{name}}', { name: teamName }) : '',
    organizationName
      ? t('Organization: {{name}}', { name: organizationName })
      : '',
  ]
    .filter(Boolean)
    .join(' · ')
}

export function TenantQuotasCard(props: TenantQuotasCardProps) {
  const { t } = useTranslation()

  if (props.loading) {
    return (
      <Card data-card-hover='false' className='gap-0 overflow-hidden py-0'>
        <CardHeader className='border-b p-3 !pb-3 sm:p-5 sm:!pb-5'>
          <Skeleton className='h-6 w-56' />
          <Skeleton className='mt-2 h-4 w-72' />
        </CardHeader>
        <CardContent className='grid gap-4 p-3 sm:grid-cols-2 sm:p-5 xl:grid-cols-3'>
          {['organization', 'team', 'project'].map((scope) => (
            <Skeleton key={scope} className='h-24 w-full' />
          ))}
        </CardContent>
      </Card>
    )
  }

  if (props.quotas.length === 0) return null

  const groups = TENANT_QUOTA_SCOPE_GROUPS.map((group) => ({
    ...group,
    entries: props.quotas.filter((entry) => entry.scope === group.scope),
  })).filter((group) => group.entries.length > 0)

  return (
    <TitledCard
      title={t('Organization, Team & Project Quotas')}
      description={t(
        'Available quota allocated to you in your organization, teams, and projects'
      )}
      icon={<WalletCards className='h-4 w-4' />}
      iconTone='success'
      disableHoverEffect
    >
      <div className='grid gap-4 sm:grid-cols-2 xl:grid-cols-3'>
        {groups.map((group) => {
          const headingId = `tenant-quota-${group.scope}`
          return (
            <section
              key={group.scope}
              aria-labelledby={headingId}
              className='min-w-0 space-y-2'
            >
              <div className='flex items-center gap-2'>
                <IconBadge tone={group.tone} size='sm'>
                  <group.icon />
                </IconBadge>
                <h3 id={headingId} className='text-sm font-semibold'>
                  {t(group.labelKey)}
                </h3>
                {/* 用户最多归属一个组织，无需展示数量徽章；团队与项目可能存在多个。 */}
                {group.scope !== 'organization' && (
                  <Badge
                    variant='secondary'
                    className='ml-auto h-5 min-w-5 justify-center px-1.5 tabular-nums'
                  >
                    {group.entries.length}
                  </Badge>
                )}
              </div>
              <ul className='max-h-80 space-y-2 overflow-y-auto pr-1'>
                {group.entries.map((entry) => {
                  const name = entry.display_name?.trim() || entry.name
                  const contextLabel = getTenantQuotaContextLabel(entry, t)
                  return (
                    <li
                      key={entry.member_id}
                      className='bg-muted/40 min-w-0 rounded-lg px-3 py-2.5'
                    >
                      <div
                        className='truncate text-sm font-medium'
                        title={name}
                      >
                        {name}
                      </div>
                      {contextLabel ? (
                        <div
                          className='text-muted-foreground truncate text-xs'
                          title={contextLabel}
                        >
                          {contextLabel}
                        </div>
                      ) : null}
                      <dl className='mt-2 flex items-center gap-4 text-xs'>
                        <div className='min-w-0'>
                          <dt className='text-muted-foreground'>
                            {t('Available')}
                          </dt>
                          <dd className='font-mono text-sm font-semibold tabular-nums'>
                            {formatQuotaWithCurrency(entry.quota, {
                              abbreviate: false,
                            })}
                          </dd>
                        </div>
                        <div className='min-w-0'>
                          <dt className='text-muted-foreground'>{t('Used')}</dt>
                          <dd className='text-muted-foreground font-mono text-sm tabular-nums'>
                            {formatQuotaWithCurrency(entry.quota_out, {
                              abbreviate: false,
                            })}
                          </dd>
                        </div>
                      </dl>
                    </li>
                  )
                })}
              </ul>
            </section>
          )
        })}
      </div>
    </TitledCard>
  )
}
