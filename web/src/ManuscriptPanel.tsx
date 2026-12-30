import type { ComponentProps } from 'react'
import { isPDFEvidenceReference } from './ManuscriptPDFEvidence'
import type { TurnReference } from './turns'
import { WorkspacePanel } from './WorkspacePanel'

type Props = Omit<ComponentProps<typeof WorkspacePanel>, 'pdfReferences'> & { references: TurnReference[] }

// The workspace owns evidence validation. Other tabs only exchange turn references.
export function ManuscriptPanel({ references, ...props }: Props) {
  return <WorkspacePanel {...props} pdfReferences={references.filter(isPDFEvidenceReference)} />
}
