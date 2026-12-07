import React from "react"
import { Button, Input, ShowTag, Form, RadioButton, Field, Select, SelectOption } from "@fider/components"
import { Tag } from "@fider/models"
import { Failure } from "@fider/services"
import { HStack } from "@fider/components/layout"

interface TagFormProps {
  name?: string
  color?: string
  isPublic?: boolean
  // parentId is the currently selected parent (0/undefined = top-level).
  parentId?: number
  // tagId is set when editing an existing tag; used to exclude self from the
  // parent options and to detect tags that already have children.
  tagId?: number
  // all tags of the tenant, used to build the two-level parent options.
  tags?: Tag[]
  onSave: (data: TagFormState) => Promise<Failure | undefined>
  onCancel: () => void
}

export interface TagFormState {
  name: string
  color: string
  isPublic: boolean
  parentId: number
  error?: Failure
}

export class TagForm extends React.Component<TagFormProps, TagFormState> {
  private visibilityPublic = { label: "Public", value: "public" }
  private visibilityPrivate = { label: "Private", value: "private" }

  constructor(props: TagFormProps) {
    super(props)
    this.state = {
      color: props.color || this.getRandomColor(),
      name: props.name || "",
      isPublic: props.isPublic || false,
      parentId: props.parentId || 0,
    }
  }

  private getRandomColor(): string {
    const letters = "0123456789ABCDEF"
    let color = ""
    for (let i = 0; i < 6; i++) {
      color += letters[Math.floor(Math.random() * 16)]
    }
    return color
  }

  private handleSave = async () => {
    const error = await this.props.onSave(this.state)
    if (error) {
      this.setState({ error })
    }
  }

  private handleCancel = async () => {
    this.props.onCancel()
  }

  private setName = (name: string) => {
    this.setState({ name })
  }

  private setColor = (color: string) => {
    this.setState({ color })
  }

  private setVisibility = (option: SelectOption) => {
    this.setState({ isPublic: option === this.visibilityPublic })
  }

  private setParent = (option?: SelectOption) => {
    this.setState({ parentId: option ? Number(option.value) : 0 })
  }

  private randomize = () => {
    this.setColor(this.getRandomColor())
  }

  private parentOptions(): SelectOption[] {
    const options: SelectOption[] = [{ value: "0", label: "No parent (top-level)" }]
    const roots = (this.props.tags || []).filter((t) => !t.parentId && t.id !== this.props.tagId)
    roots.forEach((t) => options.push({ value: String(t.id), label: t.name }))
    return options
  }

  public render() {
    const randomizer = (
      <span className="text-link text-normal text-xs ml-1" onClick={this.randomize}>
        randomize
      </span>
    )

    const hasChildren = (this.props.tags || []).some((t) => t.parentId === this.props.tagId)

    return (
      <Form error={this.state.error}>
        <div className="grid gap-2 lg:grid-cols-6">
          <Input field="name" label="Name" value={this.state.name} onChange={this.setName} />
          <Input field="color" label="Color" afterLabel={randomizer} value={this.state.color} onChange={this.setColor} />
          <RadioButton
            label="Visibility"
            field="visibility"
            defaultOption={this.state.isPublic ? this.visibilityPublic : this.visibilityPrivate}
            options={[this.visibilityPublic, this.visibilityPrivate]}
            onSelect={this.setVisibility}
          />
          <Select field="parentId" label="Parent tag" defaultValue={String(this.state.parentId)} options={this.parentOptions()} onChange={this.setParent}>
            {hasChildren && <div className="text-xs text-muted mt-1">This tag has child tags and must stay top-level.</div>}
          </Select>
          <Field label="Preview">
            <ShowTag
              tag={{
                id: 0,
                slug: "",
                name: this.state.name,
                color: this.state.color,
                isPublic: this.state.isPublic,
                parentId: this.state.parentId,
              }}
            />
          </Field>
          <HStack>
            <Button variant="primary" onClick={this.handleSave}>
              Save
            </Button>
            <Button onClick={this.handleCancel} variant="tertiary">
              Cancel
            </Button>
          </HStack>
        </div>
      </Form>
    )
  }
}
