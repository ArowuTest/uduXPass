import React, { useState, useEffect } from 'react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import {
  Building,
  Search,
  RefreshCw,
  Mail,
  Globe,
  CheckCircle,
  XCircle,
  Calendar
} from 'lucide-react'

interface Organizer {
  id: string
  name: string
  slug: string
  email: string
  description: string
  is_active: boolean
  created_at: string
  updated_at: string
}

const AdminOrganizersPage: React.FC = () => {
  const [organizers, setOrganizers] = useState<Organizer[]>([])
  const [filteredOrganizers, setFilteredOrganizers] = useState<Organizer[]>([])
  const [isLoading, setIsLoading] = useState(true)
  const [searchTerm, setSearchTerm] = useState('')
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    fetchOrganizers()
  }, [])

  useEffect(() => {
    const lower = searchTerm.toLowerCase()
    setFilteredOrganizers(
      organizers.filter(
        o =>
          o.name.toLowerCase().includes(lower) ||
          o.email.toLowerCase().includes(lower) ||
          o.slug.toLowerCase().includes(lower)
      )
    )
  }, [organizers, searchTerm])

  const fetchOrganizers = async () => {
    setIsLoading(true)
    setError(null)
    try {
      const adminToken = localStorage.getItem('adminToken')
      const response = await fetch('/v1/admin/organizers', {
        headers: {
          Authorization: `Bearer ${adminToken}`,
          'Content-Type': 'application/json'
        }
      })
      if (response.ok) {
        const result = await response.json()
        // Backend returns { data: [...] } directly (no double-wrap for this endpoint)
        const raw = result.data || []
        setOrganizers(Array.isArray(raw) ? raw : raw.organizers || [])
      } else {
        setError('Failed to load organizers')
      }
    } catch (err) {
      setError('Network error while loading organizers')
    } finally {
      setIsLoading(false)
    }
  }

  const formatDate = (dateString: string) =>
    new Date(dateString).toLocaleDateString('en-NG', {
      year: 'numeric',
      month: 'short',
      day: 'numeric'
    })

  const activeCount = organizers.filter(o => o.is_active).length
  const inactiveCount = organizers.filter(o => !o.is_active).length

  if (isLoading) {
    return (
      <div className="flex items-center justify-center min-h-screen">
        <div className="text-center">
          <div className="animate-spin rounded-full h-12 w-12 border-b-2 border-primary mx-auto mb-4" />
          <p className="text-muted-foreground">Loading organizers...</p>
        </div>
      </div>
    )
  }

  return (
    <div className="p-6 space-y-6">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold">Organizer Management</h1>
          <p className="text-muted-foreground">Manage event organizers on the platform</p>
        </div>
        <Button variant="outline" onClick={fetchOrganizers}>
          <RefreshCw className="h-4 w-4 mr-2" />
          Refresh
        </Button>
      </div>

      {/* Stats */}
      <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
        <Card>
          <CardContent className="pt-6">
            <div className="flex items-center gap-3">
              <Building className="h-8 w-8 text-primary" />
              <div>
                <p className="text-sm text-muted-foreground">Total Organizers</p>
                <p className="text-2xl font-bold">{organizers.length}</p>
              </div>
            </div>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="pt-6">
            <div className="flex items-center gap-3">
              <CheckCircle className="h-8 w-8 text-green-500" />
              <div>
                <p className="text-sm text-muted-foreground">Active</p>
                <p className="text-2xl font-bold text-green-600">{activeCount}</p>
              </div>
            </div>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="pt-6">
            <div className="flex items-center gap-3">
              <XCircle className="h-8 w-8 text-red-500" />
              <div>
                <p className="text-sm text-muted-foreground">Inactive</p>
                <p className="text-2xl font-bold text-red-600">{inactiveCount}</p>
              </div>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Search */}
      <div className="relative">
        <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
        <Input
          className="pl-10"
          placeholder="Search organizers by name, email, or slug..."
          value={searchTerm}
          onChange={e => setSearchTerm(e.target.value)}
        />
      </div>

      {/* Error */}
      {error && (
        <div className="bg-destructive/10 border border-destructive/20 rounded-lg p-4 text-destructive">
          {error}
        </div>
      )}

      {/* Organizers List */}
      <Card>
        <CardHeader>
          <CardTitle>Organizers ({filteredOrganizers.length})</CardTitle>
        </CardHeader>
        <CardContent>
          {filteredOrganizers.length === 0 ? (
            <div className="text-center py-12">
              <Building className="h-12 w-12 text-muted-foreground mx-auto mb-4" />
              <p className="text-muted-foreground">No organizers found</p>
            </div>
          ) : (
            <div className="space-y-4">
              {filteredOrganizers.map(org => (
                <div
                  key={org.id}
                  className="flex items-start justify-between p-4 border rounded-lg hover:bg-muted/50 transition-colors"
                >
                  <div className="flex items-start gap-4">
                    <div className="h-10 w-10 rounded-full bg-primary/10 flex items-center justify-center flex-shrink-0">
                      <Building className="h-5 w-5 text-primary" />
                    </div>
                    <div>
                      <div className="flex items-center gap-2">
                        <p className="font-semibold">{org.name}</p>
                        <Badge
                          className={
                            org.is_active
                              ? 'bg-green-100 text-green-800'
                              : 'bg-red-100 text-red-800'
                          }
                        >
                          {org.is_active ? 'Active' : 'Inactive'}
                        </Badge>
                      </div>
                      {org.description && (
                        <p className="text-sm text-muted-foreground mt-0.5">{org.description}</p>
                      )}
                      <div className="flex items-center gap-4 mt-2 text-sm text-muted-foreground">
                        <span className="flex items-center gap-1">
                          <Mail className="h-3.5 w-3.5" />
                          {org.email}
                        </span>
                        <span className="flex items-center gap-1">
                          <Globe className="h-3.5 w-3.5" />
                          {org.slug}
                        </span>
                        <span className="flex items-center gap-1">
                          <Calendar className="h-3.5 w-3.5" />
                          Joined {formatDate(org.created_at)}
                        </span>
                      </div>
                    </div>
                  </div>
                  <div className="text-xs text-muted-foreground font-mono">
                    {org.id.substring(0, 8)}...
                  </div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}

export default AdminOrganizersPage
