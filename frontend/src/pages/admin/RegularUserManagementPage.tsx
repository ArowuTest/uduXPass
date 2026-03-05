import React, { useState, useEffect } from 'react'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { 
  Users,
  Search,
  RefreshCw,
  User,
  Mail,
  Phone,
  Calendar,
  UserCheck,
  UserX,
  ShieldCheck,
  ShieldOff,
  Eye,
  MoreHorizontal,
  Download
} from 'lucide-react'
import { useToast } from '@/components/ui/use-toast'

// Matches actual API response from /admin/users
interface RegularUser {
  id: string
  email: string
  phone?: string
  first_name: string
  last_name: string
  auth_provider: string
  email_verified: boolean
  phone_verified: boolean
  is_active: boolean
  settings: Record<string, unknown>
  created_at: string
  updated_at: string
}

interface ApiPagination {
  page: number
  limit: number
  total: number
  total_pages: number
  has_next: boolean
  has_prev: boolean
}

const RegularUserManagementPage: React.FC = () => {
  const { toast } = useToast()
  const [users, setUsers] = useState<RegularUser[]>([])
  const [filteredUsers, setFilteredUsers] = useState<RegularUser[]>([])
  const [isLoading, setIsLoading] = useState<boolean>(true)
  const [searchTerm, setSearchTerm] = useState<string>('')
  const [statusFilter, setStatusFilter] = useState<string>('all')
  const [selectedUser, setSelectedUser] = useState<RegularUser | null>(null)
  const [showUserDialog, setShowUserDialog] = useState<boolean>(false)
  const [pagination, setPagination] = useState<ApiPagination | null>(null)
  const [isExporting, setIsExporting] = useState<boolean>(false)

  useEffect(() => {
    fetchUsers()
  }, [])

  useEffect(() => {
    filterUsers()
  }, [users, searchTerm, statusFilter])

  const fetchUsers = async (): Promise<void> => {
    setIsLoading(true)
    try {
      const adminToken = localStorage.getItem('adminToken')
      const response = await fetch('/v1/admin/users?limit=100', {
        headers: {
          'Authorization': `Bearer ${adminToken}`,
          'Content-Type': 'application/json'
        }
      })
      
      if (response.ok) {
        const result = await response.json()
        // Backend returns: { data: { users: [...], pagination: {...} }, success: true }
        const responseData = result?.data || result
        const usersList = responseData?.users || responseData?.data || []
        const paginationData = responseData?.pagination || null
        setUsers(Array.isArray(usersList) ? usersList : [])
        setPagination(paginationData)
      } else {
        toast({ title: 'Error', description: 'Failed to fetch users', variant: 'destructive' })
      }
    } catch (error) {
      console.error('Failed to fetch users:', error)
      toast({ title: 'Error', description: 'An error occurred while fetching users', variant: 'destructive' })
    } finally {
      setIsLoading(false)
    }
  }

  const filterUsers = (): void => {
    let filtered = users

    if (searchTerm) {
      const term = searchTerm.toLowerCase()
      filtered = filtered.filter(user => 
        user.first_name?.toLowerCase().includes(term) ||
        user.last_name?.toLowerCase().includes(term) ||
        user.email?.toLowerCase().includes(term) ||
        user.phone?.includes(term)
      )
    }

    if (statusFilter === 'active') {
      filtered = filtered.filter(user => user.is_active)
    } else if (statusFilter === 'inactive') {
      filtered = filtered.filter(user => !user.is_active)
    } else if (statusFilter === 'email_verified') {
      filtered = filtered.filter(user => user.email_verified)
    } else if (statusFilter === 'phone_verified') {
      filtered = filtered.filter(user => user.phone_verified)
    }

    setFilteredUsers(filtered)
  }

  const handleViewUser = async (userId: string): Promise<void> => {
    try {
      const adminToken = localStorage.getItem('adminToken')
      const response = await fetch(`/v1/admin/users/${userId}`, {
        headers: {
          'Authorization': `Bearer ${adminToken}`,
          'Content-Type': 'application/json'
        }
      })
      
      if (response.ok) {
        const result = await response.json()
        const userData = result?.data || result
        setSelectedUser(userData)
        setShowUserDialog(true)
      }
    } catch (error) {
      console.error('Failed to fetch user details:', error)
    }
  }

  const handleExportUsers = async (): Promise<void> => {
    setIsExporting(true)
    try {
      // Build CSV from current filtered users
      const headers = ['ID', 'First Name', 'Last Name', 'Email', 'Phone', 'Auth Provider', 'Email Verified', 'Phone Verified', 'Active', 'Created At']
      const rows = filteredUsers.map(u => [
        u.id, u.first_name, u.last_name, u.email, u.phone || '',
        u.auth_provider, u.email_verified, u.phone_verified, u.is_active, u.created_at
      ])
      const csv = [headers, ...rows].map(r => r.join(',')).join('\n')
      const blob = new Blob([csv], { type: 'text/csv' })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `users-${new Date().toISOString().split('T')[0]}.csv`
      a.click()
      URL.revokeObjectURL(url)
      toast({ title: 'Success', description: 'Users exported successfully' })
    } catch (error) {
      toast({ title: 'Error', description: 'Failed to export users', variant: 'destructive' })
    } finally {
      setIsExporting(false)
    }
  }

  const formatDate = (dateStr: string): string => {
    if (!dateStr) return 'N/A'
    try {
      return new Date(dateStr).toLocaleDateString('en-GB', {
        day: 'numeric', month: 'short', year: 'numeric'
      })
    } catch {
      return dateStr
    }
  }

  const getUserStats = () => {
    const total = pagination?.total ?? users.length
    const active = users.filter(u => u.is_active).length
    const inactive = users.filter(u => !u.is_active).length
    const emailVerified = users.filter(u => u.email_verified).length
    const phoneVerified = users.filter(u => u.phone_verified).length
    return { total, active, inactive, emailVerified, phoneVerified }
  }

  const stats = getUserStats()

  if (isLoading) {
    return (
      <div className="flex items-center justify-center min-h-[400px]">
        <div className="text-center">
          <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-amber-500 mx-auto"></div>
          <p className="mt-2 text-muted-foreground">Loading users...</p>
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex justify-between items-center">
        <div>
          <h1 className="text-3xl font-bold tracking-tight">User Management</h1>
          <p className="text-muted-foreground">
            Manage registered customers and platform users
          </p>
        </div>
        <div className="flex items-center space-x-2">
          <Button variant="outline" onClick={fetchUsers}>
            <RefreshCw className="h-4 w-4 mr-2" />
            Refresh
          </Button>
          <Button 
            variant="outline" 
            onClick={handleExportUsers}
            disabled={isExporting}
          >
            <Download className="h-4 w-4 mr-2" />
            {isExporting ? 'Exporting...' : 'Export Users'}
          </Button>
        </div>
      </div>

      {/* Stats Cards */}
      <div className="grid gap-4 md:grid-cols-5">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Total Users</CardTitle>
            <Users className="h-4 w-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold">{stats.total}</div>
            <p className="text-xs text-muted-foreground">Registered customers</p>
          </CardContent>
        </Card>
        
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Active</CardTitle>
            <UserCheck className="h-4 w-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold text-green-600">{stats.active}</div>
            <p className="text-xs text-muted-foreground">Currently active</p>
          </CardContent>
        </Card>
        
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Inactive</CardTitle>
            <UserX className="h-4 w-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold text-red-600">{stats.inactive}</div>
            <p className="text-xs text-muted-foreground">Inactive accounts</p>
          </CardContent>
        </Card>
        
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Email Verified</CardTitle>
            <ShieldCheck className="h-4 w-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold text-amber-500">{stats.emailVerified}</div>
            <p className="text-xs text-muted-foreground">Verified emails</p>
          </CardContent>
        </Card>
        
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Phone Verified</CardTitle>
            <ShieldOff className="h-4 w-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold text-blue-600">{stats.phoneVerified}</div>
            <p className="text-xs text-muted-foreground">Verified phones</p>
          </CardContent>
        </Card>
      </div>

      {/* Filters */}
      <Card>
        <CardContent className="pt-6">
          <div className="flex items-center space-x-4">
            <div className="flex-1">
              <div className="relative">
                <Search className="absolute left-3 top-1/2 transform -translate-y-1/2 h-4 w-4 text-muted-foreground" />
                <Input
                  placeholder="Search users by name, email, or phone..."
                  value={searchTerm}
                  onChange={(e) => setSearchTerm(e.target.value)}
                  className="pl-10"
                />
              </div>
            </div>
            <Select value={statusFilter} onValueChange={setStatusFilter}>
              <SelectTrigger className="w-[200px]">
                <SelectValue placeholder="Filter by status" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Users</SelectItem>
                <SelectItem value="active">Active</SelectItem>
                <SelectItem value="inactive">Inactive</SelectItem>
                <SelectItem value="email_verified">Email Verified</SelectItem>
                <SelectItem value="phone_verified">Phone Verified</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </CardContent>
      </Card>

      {/* Users Table */}
      <Card>
        <CardHeader>
          <CardTitle>Users ({filteredUsers.length})</CardTitle>
          <CardDescription>
            Registered customers and their account details
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          {filteredUsers.length === 0 ? (
            <div className="flex flex-col items-center justify-center py-16 text-center">
              <Users className="h-12 w-12 text-muted-foreground mb-4" />
              <h3 className="text-lg font-semibold mb-2">No Users Found</h3>
              <p className="text-muted-foreground text-sm">
                {searchTerm || statusFilter !== 'all' 
                  ? 'No users match your current filters.' 
                  : 'No registered users yet.'}
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full">
                <thead className="border-b">
                  <tr>
                    <th className="text-left p-4 font-medium text-muted-foreground">User</th>
                    <th className="text-left p-4 font-medium text-muted-foreground">Contact</th>
                    <th className="text-left p-4 font-medium text-muted-foreground">Auth</th>
                    <th className="text-left p-4 font-medium text-muted-foreground">Verified</th>
                    <th className="text-left p-4 font-medium text-muted-foreground">Status</th>
                    <th className="text-left p-4 font-medium text-muted-foreground">Joined</th>
                    <th className="text-left p-4 font-medium text-muted-foreground">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {filteredUsers.map((user) => (
                    <tr key={user.id} className="border-b hover:bg-muted/30 transition-colors">
                      <td className="p-4">
                        <div className="flex items-center space-x-3">
                          <div className="w-9 h-9 bg-amber-100 dark:bg-amber-900/30 rounded-full flex items-center justify-center flex-shrink-0">
                            <User className="h-4 w-4 text-amber-600" />
                          </div>
                          <div>
                            <div className="font-medium">
                              {user.first_name} {user.last_name}
                            </div>
                            <div className="text-xs text-muted-foreground truncate max-w-[140px]">
                              {user.id.substring(0, 8)}...
                            </div>
                          </div>
                        </div>
                      </td>
                      <td className="p-4">
                        <div className="space-y-1">
                          <div className="text-sm flex items-center gap-1">
                            <Mail className="h-3 w-3 text-muted-foreground flex-shrink-0" />
                            <span className="truncate max-w-[180px]">{user.email}</span>
                          </div>
                          {user.phone && (
                            <div className="text-sm flex items-center gap-1">
                              <Phone className="h-3 w-3 text-muted-foreground flex-shrink-0" />
                              {user.phone}
                            </div>
                          )}
                        </div>
                      </td>
                      <td className="p-4">
                        <Badge variant="outline" className="capitalize text-xs">
                          {user.auth_provider || 'email'}
                        </Badge>
                      </td>
                      <td className="p-4">
                        <div className="flex flex-col gap-1">
                          <div className="flex items-center gap-1 text-xs">
                            {user.email_verified 
                              ? <ShieldCheck className="h-3 w-3 text-green-500" /> 
                              : <ShieldOff className="h-3 w-3 text-muted-foreground" />}
                            <span className={user.email_verified ? 'text-green-600' : 'text-muted-foreground'}>
                              Email
                            </span>
                          </div>
                          <div className="flex items-center gap-1 text-xs">
                            {user.phone_verified 
                              ? <ShieldCheck className="h-3 w-3 text-green-500" /> 
                              : <ShieldOff className="h-3 w-3 text-muted-foreground" />}
                            <span className={user.phone_verified ? 'text-green-600' : 'text-muted-foreground'}>
                              Phone
                            </span>
                          </div>
                        </div>
                      </td>
                      <td className="p-4">
                        <Badge 
                          variant={user.is_active ? 'default' : 'secondary'}
                          className={user.is_active 
                            ? 'bg-green-100 text-green-800 dark:bg-green-900/30 dark:text-green-400' 
                            : 'bg-red-100 text-red-800 dark:bg-red-900/30 dark:text-red-400'
                          }
                        >
                          {user.is_active ? 'Active' : 'Inactive'}
                        </Badge>
                      </td>
                      <td className="p-4">
                        <div className="flex items-center text-sm text-muted-foreground gap-1">
                          <Calendar className="h-3 w-3" />
                          {formatDate(user.created_at)}
                        </div>
                      </td>
                      <td className="p-4">
                        <Button 
                          variant="ghost" 
                          size="sm"
                          onClick={() => handleViewUser(user.id)}
                          title="View user details"
                        >
                          <Eye className="h-4 w-4" />
                        </Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>

      {/* User Detail Dialog */}
      <Dialog open={showUserDialog} onOpenChange={setShowUserDialog}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>User Details</DialogTitle>
            <DialogDescription>
              Full profile information for this customer
            </DialogDescription>
          </DialogHeader>
          
          {selectedUser && (
            <div className="space-y-4">
              <div className="flex items-center space-x-4">
                <div className="w-14 h-14 bg-amber-100 dark:bg-amber-900/30 rounded-full flex items-center justify-center">
                  <User className="h-7 w-7 text-amber-600" />
                </div>
                <div>
                  <h3 className="font-semibold text-lg">
                    {selectedUser.first_name} {selectedUser.last_name}
                  </h3>
                  <p className="text-sm text-muted-foreground">{selectedUser.email}</p>
                </div>
              </div>
              
              <div className="grid grid-cols-2 gap-3 text-sm">
                <div>
                  <span className="text-muted-foreground">User ID</span>
                  <p className="font-mono text-xs mt-0.5 truncate">{selectedUser.id}</p>
                </div>
                <div>
                  <span className="text-muted-foreground">Auth Provider</span>
                  <p className="capitalize mt-0.5">{selectedUser.auth_provider}</p>
                </div>
                <div>
                  <span className="text-muted-foreground">Phone</span>
                  <p className="mt-0.5">{selectedUser.phone || 'Not provided'}</p>
                </div>
                <div>
                  <span className="text-muted-foreground">Status</span>
                  <p className="mt-0.5">
                    <Badge 
                      variant={selectedUser.is_active ? 'default' : 'secondary'}
                      className={selectedUser.is_active 
                        ? 'bg-green-100 text-green-800' 
                        : 'bg-red-100 text-red-800'
                      }
                    >
                      {selectedUser.is_active ? 'Active' : 'Inactive'}
                    </Badge>
                  </p>
                </div>
                <div>
                  <span className="text-muted-foreground">Email Verified</span>
                  <p className="mt-0.5">
                    {selectedUser.email_verified 
                      ? <span className="text-green-600">✓ Verified</span>
                      : <span className="text-muted-foreground">Not verified</span>
                    }
                  </p>
                </div>
                <div>
                  <span className="text-muted-foreground">Phone Verified</span>
                  <p className="mt-0.5">
                    {selectedUser.phone_verified 
                      ? <span className="text-green-600">✓ Verified</span>
                      : <span className="text-muted-foreground">Not verified</span>
                    }
                  </p>
                </div>
                <div>
                  <span className="text-muted-foreground">Joined</span>
                  <p className="mt-0.5">{formatDate(selectedUser.created_at)}</p>
                </div>
                <div>
                  <span className="text-muted-foreground">Last Updated</span>
                  <p className="mt-0.5">{formatDate(selectedUser.updated_at)}</p>
                </div>
              </div>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}

export default RegularUserManagementPage
