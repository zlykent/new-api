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
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { UsersRound } from 'lucide-react'
import { type FormEvent, useEffect, useMemo, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  SideDrawerSection,
  SideDrawerSectionHeader,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
  sideDrawerSwitchItemClassName,
} from '@/components/drawer-layout'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { getCurrencyLabel } from '@/lib/currency'
import { getEditableQuotaStep } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { ROLE } from '@/lib/roles'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { createTeam, getOrganizations, updateTeam } from '../api'
import { TENANT_ERROR_MESSAGES, TENANT_SUCCESS_MESSAGES } from '../constants'
import { useTenantModelNames } from '../hooks/use-tenant-models'
import {
  getTeamFormSchema,
  TEAM_FORM_DEFAULT_VALUES,
  transformTeamFormToPayload,
  transformTeamToFormDefaults,
  type TeamFormValues,
} from '../lib'
import { fetchAllPages } from '../lib/fetch-all-pages'
import { getTenantDisplayName } from '../lib/tenant-display'
import type { TeamResponse } from '../types'
import { TenantModelConfigSection } from './tenant-model-config-section'
import { TenantPolicyFields } from './tenant-policy-fields'

type TeamMutateDrawerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  currentRow?: TeamResponse
  defaultOrganizationId?: number
  onSaved?: () => void
}

export function TeamMutateDrawer(props: TeamMutateDrawerProps) {
  const { t } = useTranslation()
  const isUpdate = !!props.currentRow
  const isAdmin = useAuthStore(
    (state) => (state.auth.user?.role ?? 0) >= ROLE.ADMIN
  )
  const [isSubmitting, setIsSubmitting] = useState(false)

  const form = useForm<TeamFormValues>({
    resolver: zodResolver(getTeamFormSchema(t)),
    defaultValues: TEAM_FORM_DEFAULT_VALUES,
  })

  const unlimitedMemberBudget = useWatch({
    control: form.control,
    name: 'team_member_unlimited',
  })
  const selectedOrganizationId = useWatch({
    control: form.control,
    name: 'organization_id',
  })

  const { data: organizationsData } = useQuery({
    queryKey: ['tenant-organizations-options'],
    queryFn: async () =>
      requireServerSuccess(
        await fetchAllPages((p) => getOrganizations({ page_size: 100, p }))
      ),
    enabled: props.open,
    staleTime: 0,
  })

  const organizations = useMemo(() => {
    const items = organizationsData?.data?.items
    return Array.isArray(items) ? items : []
  }, [organizationsData])
  const modelNames = useTenantModelNames(props.open)

  // 用户最多归属一个组织：非全局管理员创建团队时，归属该组织或不属于任何组织，无需选择。
  const autoOrganization =
    !isUpdate && !isAdmin && organizations.length === 1
      ? organizations[0]
      : undefined
  const showOrganizationField = isUpdate || isAdmin

  useEffect(() => {
    if (!props.open) return
    if (props.currentRow) {
      form.reset(transformTeamToFormDefaults(props.currentRow))
    } else {
      form.reset({
        ...TEAM_FORM_DEFAULT_VALUES,
        organization_id: props.defaultOrganizationId ?? 0,
      })
    }
  }, [props.open, props.currentRow, props.defaultOrganizationId, form])

  // 非全局管理员只能把团队创建在所属组织下，存在所属组织时直接自动归属。
  useEffect(() => {
    if (!props.open || isUpdate || isAdmin) return
    if (organizations.length !== 1) return
    if (selectedOrganizationId === organizations[0].id) return
    form.setValue('organization_id', organizations[0].id)
  }, [
    props.open,
    isUpdate,
    isAdmin,
    organizations,
    selectedOrganizationId,
    form,
  ])

  const organizationOptions = useMemo(() => {
    const options = [
      ...(isAdmin ? [{ value: '0', label: t('No organization') }] : []),
      ...organizations.map((organization) => ({
        value: String(organization.id),
        label: getTenantDisplayName(organization),
      })),
    ]
    const currentId = props.currentRow?.organization_id ?? 0
    if (currentId > 0 && !organizations.some((org) => org.id === currentId)) {
      options.push({
        value: String(currentId),
        label:
          props.currentRow?.organization_name ||
          t('Organization #{{id}}', { id: currentId }),
      })
    }
    return options
  }, [isAdmin, organizations, props.currentRow, t])

  const quotaStep = getEditableQuotaStep()
  const currencyLabel = getCurrencyLabel()

  const onSubmit = async (data: TeamFormValues) => {
    const organizationId = data.organization_id || autoOrganization?.id || 0
    setIsSubmitting(true)
    try {
      const payload = transformTeamFormToPayload(
        { ...data, organization_id: organizationId },
        isUpdate
      )
      if (isUpdate && props.currentRow) {
        const result = await updateTeam(props.currentRow.id, payload)
        if (result.success) {
          toast.success(t(TENANT_SUCCESS_MESSAGES.TEAM_UPDATED))
          props.onOpenChange(false)
          props.onSaved?.()
        } else {
          handleServerError(result, t(TENANT_ERROR_MESSAGES.TEAM_UPDATE_FAILED))
        }
      } else {
        const result = await createTeam(payload)
        if (result.success) {
          toast.success(t(TENANT_SUCCESS_MESSAGES.TEAM_CREATED))
          props.onOpenChange(false)
          props.onSaved?.()
        } else {
          handleServerError(result, t(TENANT_ERROR_MESSAGES.TEAM_CREATE_FAILED))
        }
      }
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsSubmitting(false)
    }
  }

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    void form.handleSubmit(onSubmit)(event)
  }

  return (
    <Sheet open={props.open} onOpenChange={props.onOpenChange}>
      <SheetContent className={sideDrawerContentClassName('sm:max-w-[640px]')}>
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle>
            {isUpdate ? t('Update Team') : t('Create Team')}
          </SheetTitle>
          <SheetDescription>
            {isUpdate
              ? t('Update the team settings and policies.')
              : t(
                  'Create a team to group projects, members, and API keys under shared policies.'
                )}
          </SheetDescription>
        </SheetHeader>
        <Form {...form}>
          <form
            id='team-form'
            onSubmit={handleSubmit}
            className={sideDrawerFormClassName()}
            aria-busy={isSubmitting}
            noValidate
          >
            <fieldset disabled={isSubmitting} className='contents'>
              <SideDrawerSection>
                <SideDrawerSectionHeader
                  title={t('Basic Information')}
                  description={t('Organization, name, and per-member budget.')}
                  icon={<UsersRound className='size-4' />}
                  iconTone='primary'
                />
                {showOrganizationField && (
                  <FormField
                    control={form.control}
                    name='organization_id'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Organization')}</FormLabel>
                        <FormControl>
                          <Combobox
                            options={organizationOptions}
                            value={String(field.value || 0)}
                            onValueChange={(value) =>
                              field.onChange(Number(value) || 0)
                            }
                            disabled={isUpdate}
                            placeholder={t('Select an organization')}
                            searchPlaceholder={t('Search organizations...')}
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'The team belongs to this organization and inherits its budgets and model whitelist.'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}
                <FormField
                  control={form.control}
                  name='name'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Name')}</FormLabel>
                      <FormControl>
                        <Input {...field} placeholder={t('Enter team name')} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='display_name'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Display name')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          placeholder={t('Enter display name')}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='team_member_unlimited'
                  render={({ field }) => (
                    <FormItem className={sideDrawerSwitchItemClassName()}>
                      <div className='flex flex-col gap-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Unlimited member budget')}
                        </FormLabel>
                        <FormDescription className='text-xs'>
                          {t(
                            'When disabled, each team member gets a default spending cap.'
                          )}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={!!field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
                {!unlimitedMemberBudget && (
                  <FormField
                    control={form.control}
                    name='team_member_budget_amount'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {t('Team member budget ({{currency}})', {
                            currency: currencyLabel,
                          })}
                        </FormLabel>
                        <FormControl>
                          <Input
                            name={field.name}
                            ref={field.ref}
                            onBlur={field.onBlur}
                            value={field.value}
                            type='number'
                            min='0'
                            step={quotaStep}
                            onChange={(event) =>
                              field.onChange(
                                Number.parseFloat(event.target.value) || 0
                              )
                            }
                          />
                        </FormControl>
                        <FormDescription>
                          {t(
                            'Default budget for each team member when no per-member budget is set.'
                          )}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}
              </SideDrawerSection>
              <TenantModelConfigSection
                models={modelNames}
                disabled={isSubmitting}
              />
              <TenantPolicyFields enabled={props.open} />
            </fieldset>
          </form>
        </Form>
        <SheetFooter className={sideDrawerFooterClassName()}>
          <SheetClose render={<Button variant='outline' />}>
            {t('Close')}
          </SheetClose>
          <Button
            form='team-form'
            type='submit'
            disabled={isSubmitting}
            aria-busy={isSubmitting}
          >
            {isSubmitting ? t('Saving...') : t('Save changes')}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}
