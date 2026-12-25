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
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { TFunction } from 'i18next'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { describe, expect, test, vi } from 'vitest'

import { Form } from '@/components/ui/form'

import { ModelConfigField } from '../components/model-config-field'
import { TenantModelConfigSection } from '../components/tenant-model-config-section'
import {
  collectModelNames,
  getProjectFormSchema,
  parseModelCustomParamRows,
  parseModelLimitRows,
  PROJECT_FORM_DEFAULT_VALUES,
  serializeModelCustomParamRows,
  serializeModelLimitRows,
  updateModelConfigRow,
  type ProjectFormValues,
} from '../lib'

const testT = ((key: string) => key) as TFunction

function ControlledConfigField() {
  const [rpm, setRpm] = useState('')
  const [tpm, setTpm] = useState('')
  const [params, setParams] = useState('')
  return (
    <ModelConfigField
      models={['gpt-4o', 'claude-3']}
      rpmLimits={{ value: rpm, onChange: setRpm }}
      tpmLimits={{ value: tpm, onChange: setTpm }}
      customParams={{ value: params, onChange: setParams }}
    />
  )
}

describe('model config rows', () => {
  test('parses and serializes limit maps while omitting empty values', () => {
    expect(parseModelLimitRows('')).toEqual([])
    expect(parseModelLimitRows('not-json')).toEqual([])
    expect(parseModelLimitRows('{" gpt-4o ":60," ":"x","bad":"x"}')).toEqual([
      { model: 'gpt-4o', value: '60' },
      { model: 'bad', value: '' },
    ])
    expect(
      serializeModelLimitRows([
        { model: ' gpt-4o ', value: ' 60 ' },
        { model: '', value: '5' },
        { model: 'claude-3', value: '' },
        { model: 'broken', value: 'abc' },
        { model: 'negative', value: '-5' },
      ])
    ).toBe('{"gpt-4o":60,"negative":-5}')
    expect(serializeModelLimitRows([])).toBe('')
  })

  test('updates one model row and removes it when the value is cleared', () => {
    const rows = [{ model: 'gpt-4o', value: '60' }]
    expect(updateModelConfigRow(rows, 'claude-3', '30')).toEqual([
      { model: 'gpt-4o', value: '60' },
      { model: 'claude-3', value: '30' },
    ])
    expect(updateModelConfigRow(rows, 'gpt-4o', '10')).toEqual([
      { model: 'gpt-4o', value: '10' },
    ])
    expect(updateModelConfigRow(rows, 'gpt-4o', '  ')).toEqual([])
    expect(updateModelConfigRow(rows, ' ', '5')).toEqual(rows)
  })

  test('lists known models first and appends configured extras once', () => {
    expect(
      collectModelNames(
        ['gpt-4o', 'claude-3', ' gpt-4o '],
        [
          { model: 'claude-3', value: '5' },
          { model: 'legacy', value: '1' },
          { model: ' ', value: '2' },
        ]
      )
    ).toEqual(['gpt-4o', 'claude-3', 'legacy'])
    expect(collectModelNames([], [])).toEqual([])
  })

  test('formats per-model custom params while trimming model names', () => {
    expect(
      parseModelCustomParamRows('{" gpt-4o ":{"temperature":0.2}," ":{"x":1}}')
    ).toEqual([{ model: 'gpt-4o', value: '{\n  "temperature": 0.2\n}' }])
    expect(parseModelCustomParamRows('[]')).toEqual([])
    expect(
      serializeModelCustomParamRows([{ model: 'gpt-4o', value: '' }])
    ).toBe('{\n  "gpt-4o": {}\n}')
    const mixed = serializeModelCustomParamRows([
      { model: ' gpt-4o ', value: '{"temperature":' },
      { model: 'claude-3', value: '{"top_p":1}' },
    ])
    expect(JSON.parse(mixed)).toEqual({
      'gpt-4o': '{"temperature":',
      'claude-3': { top_p: 1 },
    })
    expect(serializeModelCustomParamRows([])).toBe('')
  })
})

describe('ModelConfigField', () => {
  test('shows inline RPM and TPM inputs beside custom params in a single table', async () => {
    const user = userEvent.setup()
    const rpmChange = vi.fn<(value: string) => void>()
    const tpmChange = vi.fn<(value: string) => void>()
    const paramsChange = vi.fn<(value: string) => void>()
    render(
      <ModelConfigField
        models={['gpt-4o', 'claude-3']}
        rpmLimits={{ value: '', onChange: rpmChange }}
        tpmLimits={{ value: '', onChange: tpmChange }}
        customParams={{ value: '', onChange: paramsChange }}
      />
    )

    expect(screen.getAllByRole('table')).toHaveLength(1)
    const table = screen.getByRole('table')
    expect(
      within(table)
        .getAllByRole('columnheader')
        .map((header) => header.textContent)
    ).toEqual(['Model', 'RPM', 'TPM', 'Custom parameters', 'Actions'])

    const rpmInput = within(table).getByRole('spinbutton', {
      name: 'RPM limit for gpt-4o',
    })
    const tpmInput = within(table).getByRole('spinbutton', {
      name: 'TPM limit for gpt-4o',
    })
    expect(rpmInput).toHaveValue(null)
    expect(rpmInput).toHaveAttribute('placeholder', 'Unlimited')
    expect(tpmInput).toHaveAttribute('placeholder', 'Unlimited')

    fireEvent.change(rpmInput, { target: { value: '60' } })
    expect(rpmChange).toHaveBeenLastCalledWith('{"gpt-4o":60}')
    expect(rpmInput).toHaveValue(60)

    fireEvent.change(tpmInput, { target: { value: '100000' } })
    expect(tpmChange).toHaveBeenLastCalledWith('{"gpt-4o":100000}')
    expect(tpmInput).toHaveValue(100000)

    fireEvent.change(rpmInput, { target: { value: '' } })
    expect(rpmChange).toHaveBeenLastCalledWith('')
    expect(rpmInput).toHaveValue(null)

    await user.click(
      within(table).getByRole('button', { name: 'Configure gpt-4o' })
    )
    expect(await screen.findByRole('dialog')).toBeVisible()
    expect(paramsChange).not.toHaveBeenCalled()
  })

  test('keeps multiple inline edits when the parent echoes values back', () => {
    render(<ControlledConfigField />)

    const table = screen.getByRole('table')
    fireEvent.change(
      within(table).getByRole('spinbutton', { name: 'RPM limit for gpt-4o' }),
      { target: { value: '60' } }
    )
    fireEvent.change(
      within(table).getByRole('spinbutton', {
        name: 'RPM limit for claude-3',
      }),
      { target: { value: '30' } }
    )
    fireEvent.change(
      within(table).getByRole('spinbutton', { name: 'TPM limit for gpt-4o' }),
      { target: { value: '100000' } }
    )

    expect(
      within(table).getByRole('spinbutton', { name: 'RPM limit for gpt-4o' })
    ).toHaveValue(60)
    expect(
      within(table).getByRole('spinbutton', {
        name: 'RPM limit for claude-3',
      })
    ).toHaveValue(30)
    expect(
      within(table).getByRole('spinbutton', { name: 'TPM limit for gpt-4o' })
    ).toHaveValue(100000)
  })

  test('saves model custom params from the row dialog and rejects invalid JSON', async () => {
    const onChange = vi.fn<(value: string) => void>()
    const user = userEvent.setup()
    render(
      <ModelConfigField
        models={['gpt-4o', 'claude-3']}
        customParams={{ value: '', onChange }}
      />
    )

    const table = screen.getByRole('table')
    expect(within(table).getAllByText('Not configured')).toHaveLength(2)

    await user.click(screen.getByRole('button', { name: 'Configure gpt-4o' }))
    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByRole('heading', {
        name: 'Custom parameters for gpt-4o',
      })
    ).toBeVisible()
    expect(
      within(dialog).getByText(
        "This JSON object is merged into the model's info and overrides the scope-level custom parameters."
      )
    ).toBeVisible()
    expect(
      within(dialog).queryByRole('button', { name: 'Clear' })
    ).not.toBeInTheDocument()
    const editor = await within(dialog).findByRole('textbox', {
      name: 'Custom parameters for gpt-4o',
    })
    expect(editor).toHaveValue('{}')

    fireEvent.input(editor, { target: { value: '[]' } })
    await user.click(within(dialog).getByRole('button', { name: 'Save' }))
    expect(within(dialog).getByRole('alert')).toHaveTextContent(
      'Custom params must be a JSON object'
    )
    expect(onChange).not.toHaveBeenCalled()
    expect(editor).toHaveValue('[]')

    fireEvent.input(editor, { target: { value: '{"temperature":0.2}' } })
    expect(within(dialog).queryByRole('alert')).not.toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: 'Save' }))

    expect(onChange).toHaveBeenLastCalledWith(
      '{\n  "gpt-4o": {\n    "temperature": 0.2\n  }\n}'
    )
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    const savedRow = screen
      .getByRole('button', { name: 'Configure gpt-4o' })
      .closest('tr')
    expect(savedRow).not.toBeNull()
    expect(
      within(savedRow as HTMLElement).getByText('Configured')
    ).toBeVisible()
    const otherRow = screen
      .getByRole('button', { name: 'Configure claude-3' })
      .closest('tr')
    expect(otherRow).not.toBeNull()
    expect(
      within(otherRow as HTMLElement).getByText('Not configured')
    ).toBeVisible()
  })

  test('shows configured models and clears a configured model', async () => {
    const onChange = vi.fn<(value: string) => void>()
    const user = userEvent.setup()
    render(
      <ModelConfigField
        models={['gpt-4o', 'claude-3']}
        customParams={{
          value: '{"gpt-4o":{"temperature":0.2},"claude-3":{}}',
          onChange,
        }}
      />
    )

    expect(
      within(screen.getByRole('table')).getAllByText('Configured')
    ).toHaveLength(2)

    await user.click(screen.getByRole('button', { name: 'Configure gpt-4o' }))
    let dialog = await screen.findByRole('dialog')
    expect(
      await within(dialog).findByRole('textbox', {
        name: 'Custom parameters for gpt-4o',
      })
    ).toHaveValue('{\n  "temperature": 0.2\n}')
    await user.click(within(dialog).getByRole('button', { name: 'Clear' }))

    expect(onChange).toHaveBeenLastCalledWith('{\n  "claude-3": {}\n}')
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    const clearedRow = screen
      .getByRole('button', { name: 'Configure gpt-4o' })
      .closest('tr')
    expect(clearedRow).not.toBeNull()
    expect(
      within(clearedRow as HTMLElement).getByText('Not configured')
    ).toBeVisible()

    await user.click(screen.getByRole('button', { name: 'Configure claude-3' }))
    dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Clear' }))

    expect(onChange).toHaveBeenLastCalledWith('')
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
  })

  test('keeps configured extras and rebuilds rows when values change externally', async () => {
    const user = userEvent.setup()
    const rendered = render(
      <ModelConfigField
        models={['gpt-4o']}
        rpmLimits={{ value: '{"legacy-model":12}', onChange: () => undefined }}
        customParams={{
          value: '{"legacy-model":{"top_p":1}}',
          onChange: () => undefined,
        }}
      />
    )

    const legacyRow = screen
      .getByRole('button', { name: 'Configure legacy-model' })
      .closest('tr')
    expect(legacyRow).not.toBeNull()
    expect(
      within(legacyRow as HTMLElement).getByRole('spinbutton', {
        name: 'RPM limit for legacy-model',
      })
    ).toHaveValue(12)
    expect(
      within(legacyRow as HTMLElement).getByText('Configured')
    ).toBeVisible()

    await user.click(
      screen.getByRole('button', { name: 'Configure legacy-model' })
    )
    let dialog = await screen.findByRole('dialog')
    expect(
      await within(dialog).findByRole('textbox', {
        name: 'Custom parameters for legacy-model',
      })
    ).toHaveValue('{\n  "top_p": 1\n}')

    rendered.rerender(
      <ModelConfigField
        models={['gpt-4o']}
        rpmLimits={{ value: '{"gpt-4o":7}', onChange: () => undefined }}
        customParams={{
          value: '{"gpt-4o":{"temperature":0.5}}',
          onChange: () => undefined,
        }}
      />
    )
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(
      screen.queryByRole('button', { name: 'Configure legacy-model' })
    ).not.toBeInTheDocument()
    const gptRow = screen
      .getByRole('button', { name: 'Configure gpt-4o' })
      .closest('tr')
    expect(gptRow).not.toBeNull()
    expect(
      within(gptRow as HTMLElement).getByRole('spinbutton', {
        name: 'RPM limit for gpt-4o',
      })
    ).toHaveValue(7)
    expect(within(gptRow as HTMLElement).getByText('Configured')).toBeVisible()

    await user.click(screen.getByRole('button', { name: 'Configure gpt-4o' }))
    dialog = await screen.findByRole('dialog')
    expect(
      await within(dialog).findByRole('textbox', {
        name: 'Custom parameters for gpt-4o',
      })
    ).toHaveValue('{\n  "temperature": 0.5\n}')
  })

  test('shows only custom parameter columns when limits are not configured', () => {
    render(
      <ModelConfigField
        models={['gpt-4o']}
        customParams={{ value: '{"gpt-4o":{}}', onChange: () => undefined }}
      />
    )

    const table = screen.getByRole('table')
    expect(
      within(table)
        .getAllByRole('columnheader')
        .map((header) => header.textContent)
    ).toEqual(['Model', 'Custom parameters', 'Actions'])
    expect(within(table).queryByRole('spinbutton')).not.toBeInTheDocument()
    expect(within(table).getByText('Configured')).toBeVisible()
  })

  test('shows an empty state when no models are available', () => {
    render(
      <ModelConfigField
        models={[]}
        rpmLimits={{ value: '', onChange: () => undefined }}
        customParams={{ value: '', onChange: () => undefined }}
      />
    )

    expect(screen.getByText('No models available')).toBeVisible()
    expect(screen.queryByRole('spinbutton')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /^Configure / })
    ).not.toBeInTheDocument()
  })

  test('marks limit inputs invalid when the form reports an error', () => {
    render(
      <ModelConfigField
        models={['gpt-4o']}
        rpmLimits={{
          value: '{"gpt-4o":-5}',
          onChange: () => undefined,
          invalid: true,
        }}
        tpmLimits={{ value: '', onChange: () => undefined }}
      />
    )

    const rpmInput = screen.getByRole('spinbutton', {
      name: 'RPM limit for gpt-4o',
    })
    expect(rpmInput).toHaveAttribute('aria-invalid', 'true')
    expect(rpmInput).toHaveValue(-5)
    expect(
      screen.getByRole('spinbutton', { name: 'TPM limit for gpt-4o' })
    ).not.toHaveAttribute('aria-invalid', 'true')
  })

  test('disables inline inputs, row buttons, and dialog controls while saving', async () => {
    const user = userEvent.setup()
    const fieldProps = {
      models: ['gpt-4o', 'claude-3'],
      rpmLimits: { value: '{"gpt-4o":60}', onChange: () => undefined },
      tpmLimits: { value: '{"gpt-4o":100000}', onChange: () => undefined },
      customParams: { value: '{"gpt-4o":{}}', onChange: () => undefined },
    }
    const rendered = render(<ModelConfigField {...fieldProps} disabled />)

    expect(
      screen.getByRole('spinbutton', { name: 'RPM limit for gpt-4o' })
    ).toBeDisabled()
    expect(
      screen.getByRole('spinbutton', { name: 'TPM limit for gpt-4o' })
    ).toBeDisabled()
    expect(
      screen.getByRole('button', { name: 'Configure gpt-4o' })
    ).toBeDisabled()

    rendered.rerender(<ModelConfigField {...fieldProps} />)
    await user.click(screen.getByRole('button', { name: 'Configure gpt-4o' }))
    const dialog = await screen.findByRole('dialog')
    await within(dialog).findByRole('textbox', {
      name: 'Custom parameters for gpt-4o',
    })

    rendered.rerender(<ModelConfigField {...fieldProps} disabled />)
    expect(
      within(dialog).getByRole('textbox', {
        name: 'Custom parameters for gpt-4o',
      })
    ).toBeDisabled()
    expect(within(dialog).getByRole('button', { name: 'Clear' })).toBeDisabled()
    expect(within(dialog).getByRole('button', { name: 'Save' })).toBeDisabled()
  })
})

function ProjectSectionHarness(props: {
  models: string[]
  selectedModels?: string[]
  onSubmit?: (values: ProjectFormValues) => void
}) {
  const form = useForm<ProjectFormValues>({
    resolver: zodResolver(getProjectFormSchema(testT)),
    defaultValues: {
      ...PROJECT_FORM_DEFAULT_VALUES,
      team_id: 1,
      name: 'alpha',
      models: props.selectedModels ?? [],
    },
  })
  return (
    <Form {...form}>
      <form
        noValidate
        onSubmit={form.handleSubmit((values) => props.onSubmit?.(values))}
      >
        <TenantModelConfigSection models={props.models} />
        <button type='submit'>Submit</button>
      </form>
    </Form>
  )
}

describe('TenantModelConfigSection', () => {
  test('binds inline limits and custom params to the project form', async () => {
    const onSubmit = vi.fn<(values: ProjectFormValues) => void>()
    const user = userEvent.setup()
    render(<ProjectSectionHarness models={['gpt-4o']} onSubmit={onSubmit} />)

    const rpmInput = screen.getByRole('spinbutton', {
      name: 'RPM limit for gpt-4o',
    })
    fireEvent.change(rpmInput, { target: { value: '-5' } })
    await user.click(screen.getByRole('button', { name: 'Submit' }))
    expect(
      await screen.findByText('RPM limit: Model limits cannot be negative')
    ).toBeVisible()
    expect(rpmInput).toHaveAttribute('aria-invalid', 'true')
    expect(onSubmit).not.toHaveBeenCalled()

    fireEvent.change(rpmInput, { target: { value: '60' } })
    fireEvent.change(
      screen.getByRole('spinbutton', { name: 'TPM limit for gpt-4o' }),
      { target: { value: '100000' } }
    )

    await user.click(screen.getByRole('button', { name: 'Configure gpt-4o' }))
    const dialog = await screen.findByRole('dialog')
    const editor = await within(dialog).findByRole('textbox', {
      name: 'Custom parameters for gpt-4o',
    })
    fireEvent.input(editor, { target: { value: '{"temperature":0.2}' } })
    await user.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )

    await waitFor(() =>
      expect(rpmInput).not.toHaveAttribute('aria-invalid', 'true')
    )
    await user.click(screen.getByRole('button', { name: 'Submit' }))
    await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(1))
    expect(onSubmit.mock.calls[0]?.[0]).toMatchObject({
      model_rpm_limits: '{"gpt-4o":60}',
      model_tpm_limits: '{"gpt-4o":100000}',
      model_custom_params: '{\n  "gpt-4o": {\n    "temperature": 0.2\n  }\n}',
    })
  })

  test('lists only whitelisted models in the configuration table', () => {
    render(
      <ProjectSectionHarness
        models={['gpt-4o', 'claude-3']}
        selectedModels={['gpt-4o']}
      />
    )

    expect(
      screen.getByRole('spinbutton', { name: 'RPM limit for gpt-4o' })
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('spinbutton', { name: 'RPM limit for claude-3' })
    ).not.toBeInTheDocument()
  })

  test('lists every candidate model when the whitelist is empty', () => {
    render(
      <ProjectSectionHarness
        models={['gpt-4o', 'claude-3']}
        selectedModels={[]}
      />
    )

    expect(
      screen.getByRole('spinbutton', { name: 'RPM limit for gpt-4o' })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('spinbutton', { name: 'RPM limit for claude-3' })
    ).toBeInTheDocument()
  })
})
