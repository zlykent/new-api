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
import { FolderKanban } from 'lucide-react'
import { type FormEvent, useEffect, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  SideDrawerSection,
  SideDrawerSectionHeader,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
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
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import { createProject, getTeams, updateProject } from '../api'
import { TENANT_ERROR_MESSAGES, TENANT_SUCCESS_MESSAGES } from '../constants'
import { useTenantModelNames } from '../hooks/use-tenant-models'
import {
  getProjectFormSchema,
  PROJECT_FORM_DEFAULT_VALUES,
  transformProjectFormToPayload,
  transformProjectToFormDefaults,
  type ProjectFormValues,
} from '../lib'
import { fetchAllPages } from '../lib/fetch-all-pages'
import { getTenantDisplayName } from '../lib/tenant-display'
import type { Project } from '../types'
import { TenantModelConfigSection } from './tenant-model-config-section'
import { TenantPolicyFields } from './tenant-policy-fields'

type ProjectMutateDrawerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  currentRow?: Project
  defaultTeamId?: number
  onSaved?: () => void
}

export function ProjectMutateDrawer(props: ProjectMutateDrawerProps) {
  const { t } = useTranslation()
  const isUpdate = !!props.currentRow
  const [isSubmitting, setIsSubmitting] = useState(false)

  const form = useForm<ProjectFormValues>({
    resolver: zodResolver(getProjectFormSchema(t)),
    defaultValues: PROJECT_FORM_DEFAULT_VALUES,
  })

  const { data: teamsData } = useQuery({
    queryKey: ['tenant-teams-options'],
    queryFn: async () =>
      requireServerSuccess(
        await fetchAllPages((p) => getTeams({ page_size: 100, p }))
      ),
    enabled: props.open,
    staleTime: 0,
  })

  const teams = useMemo(() => {
    const items = teamsData?.data?.items
    return Array.isArray(items) ? items : []
  }, [teamsData])
  const modelNames = useTenantModelNames(props.open)

  useEffect(() => {
    if (!props.open) return
    if (props.currentRow) {
      form.reset(transformProjectToFormDefaults(props.currentRow))
    } else {
      form.reset({
        ...PROJECT_FORM_DEFAULT_VALUES,
        team_id: props.defaultTeamId ?? 0,
      })
    }
  }, [props.open, props.currentRow, props.defaultTeamId, form])

  const teamOptions = useMemo(() => {
    const options = [
      { value: '0', label: t('Select a team') },
      ...teams.map((team) => ({
        value: String(team.id),
        label: getTenantDisplayName(team),
      })),
    ]
    const currentId = props.currentRow?.team_id ?? 0
    if (currentId > 0 && !teams.some((team) => team.id === currentId)) {
      options.push({
        value: String(currentId),
        label: t('Team #{{id}}', { id: currentId }),
      })
    }
    return options
  }, [teams, props.currentRow, t])

  const onSubmit = async (data: ProjectFormValues) => {
    setIsSubmitting(true)
    try {
      const payload = transformProjectFormToPayload(data, isUpdate)
      if (isUpdate && props.currentRow) {
        const result = await updateProject(props.currentRow.id, payload)
        if (result.success) {
          toast.success(t(TENANT_SUCCESS_MESSAGES.PROJECT_UPDATED))
          props.onOpenChange(false)
          props.onSaved?.()
        } else {
          handleServerError(
            result,
            t(TENANT_ERROR_MESSAGES.PROJECT_UPDATE_FAILED)
          )
        }
      } else {
        const result = await createProject(payload)
        if (result.success) {
          toast.success(t(TENANT_SUCCESS_MESSAGES.PROJECT_CREATED))
          props.onOpenChange(false)
          props.onSaved?.()
        } else {
          handleServerError(
            result,
            t(TENANT_ERROR_MESSAGES.PROJECT_CREATE_FAILED)
          )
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
            {isUpdate ? t('Update Project') : t('Create Project')}
          </SheetTitle>
          <SheetDescription>
            {isUpdate
              ? t('Update the project settings and policies.')
              : t(
                  'Create a project under a team to scope budgets, rate limits, and API keys.'
                )}
          </SheetDescription>
        </SheetHeader>
        <Form {...form}>
          <form
            id='project-form'
            onSubmit={handleSubmit}
            className={sideDrawerFormClassName()}
            aria-busy={isSubmitting}
            noValidate
          >
            <fieldset disabled={isSubmitting} className='contents'>
              <SideDrawerSection>
                <SideDrawerSectionHeader
                  title={t('Basic Information')}
                  description={t('Team and project information.')}
                  icon={<FolderKanban className='size-4' />}
                  iconTone='primary'
                />
                <FormField
                  control={form.control}
                  name='team_id'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Team')}</FormLabel>
                      <FormControl>
                        <Combobox
                          options={teamOptions}
                          value={String(field.value || 0)}
                          onValueChange={(value) =>
                            field.onChange(Number(value) || 0)
                          }
                          disabled={isUpdate}
                          placeholder={t('Select a team')}
                          searchPlaceholder={t('Search teams...')}
                        />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'The project belongs to this team and inherits its budgets and model whitelist.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='name'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Name')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          placeholder={t('Enter project name')}
                        />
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
            form='project-form'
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
