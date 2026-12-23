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
import { Building2 } from 'lucide-react'
import { type FormEvent, useEffect, useState } from 'react'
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

import { createOrganization, updateOrganization } from '../api'
import { TENANT_ERROR_MESSAGES, TENANT_SUCCESS_MESSAGES } from '../constants'
import { useTenantModelNames } from '../hooks/use-tenant-models'
import {
  getOrganizationFormSchema,
  ORGANIZATION_FORM_DEFAULT_VALUES,
  transformOrganizationFormToPayload,
  transformOrganizationToFormDefaults,
  type OrganizationFormValues,
} from '../lib'
import type { Organization } from '../types'
import { TenantModelConfigSection } from './tenant-model-config-section'
import { TenantPolicyFields } from './tenant-policy-fields'

type OrganizationMutateDrawerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  currentRow?: Organization
  onSaved?: () => void
}

export function OrganizationMutateDrawer(props: OrganizationMutateDrawerProps) {
  const { t } = useTranslation()
  const isUpdate = !!props.currentRow
  const [isSubmitting, setIsSubmitting] = useState(false)

  const form = useForm<OrganizationFormValues>({
    resolver: zodResolver(getOrganizationFormSchema(t)),
    defaultValues: ORGANIZATION_FORM_DEFAULT_VALUES,
  })
  const modelNames = useTenantModelNames(props.open)

  useEffect(() => {
    if (!props.open) return
    if (props.currentRow) {
      form.reset(transformOrganizationToFormDefaults(props.currentRow))
    } else {
      form.reset(ORGANIZATION_FORM_DEFAULT_VALUES)
    }
  }, [props.open, props.currentRow, form])

  const onSubmit = async (data: OrganizationFormValues) => {
    setIsSubmitting(true)
    try {
      const payload = transformOrganizationFormToPayload(data)

      if (isUpdate && props.currentRow) {
        const result = await updateOrganization(props.currentRow.id, payload)
        if (result.success) {
          toast.success(t(TENANT_SUCCESS_MESSAGES.ORGANIZATION_UPDATED))
          props.onOpenChange(false)
          props.onSaved?.()
        } else {
          handleServerError(
            result,
            t(TENANT_ERROR_MESSAGES.ORGANIZATION_UPDATE_FAILED)
          )
        }
      } else {
        const result = await createOrganization(payload)
        if (result.success) {
          toast.success(t(TENANT_SUCCESS_MESSAGES.ORGANIZATION_CREATED))
          props.onOpenChange(false)
          props.onSaved?.()
        } else {
          handleServerError(
            result,
            t(TENANT_ERROR_MESSAGES.ORGANIZATION_CREATE_FAILED)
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
            {isUpdate ? t('Update Organization') : t('Create Organization')}
          </SheetTitle>
          <SheetDescription>
            {isUpdate
              ? t('Update the organization settings.')
              : t(
                  'Create an organization to group teams and share budgets, rate limits, and custom parameters.'
                )}
          </SheetDescription>
        </SheetHeader>
        <Form {...form}>
          <form
            id='organization-form'
            onSubmit={handleSubmit}
            className={sideDrawerFormClassName()}
            aria-busy={isSubmitting}
            noValidate
          >
            <fieldset disabled={isSubmitting} className='contents'>
              <SideDrawerSection>
                <SideDrawerSectionHeader
                  title={t('Basic Information')}
                  description={t(
                    'Name and display name for this organization.'
                  )}
                  icon={<Building2 className='size-4' />}
                  iconTone='primary'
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
                          placeholder={t('Enter organization name')}
                        />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'Unique identifier of the organization. Only global admins can change it.'
                        )}
                      </FormDescription>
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
            form='organization-form'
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
