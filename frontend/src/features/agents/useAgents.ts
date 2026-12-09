import { useQuery } from '@tanstack/react-query'
import { qk } from '../../api/keys'
import { listMembers } from '../../api/workspaces'

export function useAgents(slug: string) {
  return useQuery({
    queryKey: qk.members(slug),
    queryFn: () => listMembers(slug),
    select: (members) => members.filter((m) => m.kind === 'agent'),
  })
}
