import React, { useState, useEffect } from 'react';
import { scannerUsersAPI, eventsAPI } from '@/services/api';
import { toast } from "@/components/ui/toaster";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Badge } from '@/components/ui/badge';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { Loader2, UserPlus, RefreshCw, Scan, Shield, Settings, User, CheckCircle, XCircle } from 'lucide-react';
import { Event } from '@/types/api';

interface ScannerUser {
  id: string;
  username: string;
  name: string;
  email: string;
  role: string;
  status: string;
  permissions: string[] | null;
  must_change_password: boolean;
  last_login?: string;
  created_at: string;
}

const AdminScannerUserManagementPage: React.FC = () => {
  const [scannerUsers, setScannerUsers] = useState<ScannerUser[]>([]);
  const [events, setEvents] = useState<Event[]>([]);
  const [isLoading, setIsLoading] = useState<boolean>(true);
  const [isSubmitting, setIsSubmitting] = useState<boolean>(false);
  const [showCreateUserDialog, setShowCreateUserDialog] = useState<boolean>(false);
  const [newUserData, setNewUserData] = useState({
    username: '',
    email: '',
    password: '',
    name: '',
    role: 'scanner_operator',
    event_ids: [] as string[]
  });

  useEffect(() => {
    fetchData();
  }, []);

  const fetchData = async () => {
    setIsLoading(true);
    try {
      const [usersResponse, eventsResponse] = await Promise.all([
        scannerUsersAPI.getAll(),
        eventsAPI.getAll()
      ]);

      if (usersResponse.success) {
        // adminApiRequest wraps: { success: true, data: <backend_response> }
        // Backend returns: { data: { scannerUsers: [...], pagination: {...} }, success: true }
        // So usersResponse.data = { data: { scannerUsers: [...] }, success: true }
        const responseData = usersResponse.data as any;
        const users = responseData?.data?.scannerUsers || responseData?.scannerUsers || responseData?.data || [];
        setScannerUsers(Array.isArray(users) ? users : []);
      } else {
        toast({ title: 'Error', description: (usersResponse as any).error || 'Failed to fetch scanner users.', variant: 'destructive' });
      }

      if (eventsResponse.success) {
        // Same double-wrap: eventsResponse.data = { data: { events: [...] }, success: true }
        const eventsData = eventsResponse.data as any;
        const eventsList = eventsData?.data?.events || eventsData?.events || eventsData?.data || eventsData || [];
        setEvents(Array.isArray(eventsList) ? eventsList : []);
      } else {
        toast({ title: 'Error', description: (eventsResponse as any).error || 'Failed to fetch events.', variant: 'destructive' });
      }
    } catch (error) {
      toast({ title: 'Error', description: 'An unexpected error occurred.', variant: 'destructive' });
    } finally {
      setIsLoading(false);
    }
  };

  const handleCreateUser = async (e: React.FormEvent) => {
    e.preventDefault();
    setIsSubmitting(true);
    try {
      const response = await scannerUsersAPI.create(newUserData);
      if (response.success) {
        toast({ title: 'Success', description: 'Scanner user created successfully.' });
        setShowCreateUserDialog(false);
        setNewUserData({ username: '', email: '', password: '', name: '', role: 'scanner_operator', event_ids: [] });
        fetchData();
      } else {
        toast({ title: 'Error', description: (response as any).error || 'Failed to create scanner user.', variant: 'destructive' });
      }
    } catch (error) {
      toast({ title: 'Error', description: 'An unexpected error occurred.', variant: 'destructive' });
    } finally {
      setIsSubmitting(false);
    }
  };

  const getRoleBadge = (role: string): JSX.Element => {
    const roleConfig: Record<string, { color: string; label: string; icon: React.ComponentType<any> }> = {
      scanner_operator: { color: 'bg-blue-100 text-blue-800', label: 'Operator', icon: Scan },
      lead_scanner: { color: 'bg-yellow-100 text-yellow-800', label: 'Lead Scanner', icon: Shield },
      scanner_supervisor: { color: 'bg-purple-100 text-purple-800', label: 'Supervisor', icon: Settings },
    };
    const config = roleConfig[role] || { color: 'bg-gray-100 text-gray-800', label: role, icon: User };
    const Icon = config.icon;
    return (
      <Badge className={`${config.color} flex items-center gap-1`}>
        <Icon className="h-3 w-3" />
        {config.label}
      </Badge>
    );
  };

  const getStatusBadge = (status: string): JSX.Element => {
    const isActive = status === 'active';
    return (
      <Badge className={isActive ? 'bg-green-100 text-green-800' : 'bg-red-100 text-red-800'}>
        {isActive ? <CheckCircle className="h-3 w-3 mr-1" /> : <XCircle className="h-3 w-3 mr-1" />}
        {status.charAt(0).toUpperCase() + status.slice(1)}
      </Badge>
    );
  };

  if (isLoading) {
    return <div className="flex justify-center items-center h-64"><Loader2 className="h-8 w-8 animate-spin" /></div>;
  }

  return (
    <div className="space-y-6">
      <div className="flex justify-between items-center">
        <div>
          <h1 className="text-3xl font-bold tracking-tight">Scanner User Management</h1>
          <p className="text-muted-foreground">Manage scanner user accounts, passwords, and event assignments</p>
        </div>
        <div className="flex items-center space-x-2">
          <Button variant="outline" onClick={fetchData}><RefreshCw className="h-4 w-4 mr-2" />Refresh</Button>
          <Dialog open={showCreateUserDialog} onOpenChange={setShowCreateUserDialog}>
            <DialogTrigger asChild>
              <Button><UserPlus className="h-4 w-4 mr-2" />Add Scanner User</Button>
            </DialogTrigger>
            <DialogContent className="max-w-2xl">
              <DialogHeader>
                <DialogTitle>Create New Scanner User</DialogTitle>
                <DialogDescription>Add a new scanner user account with role and event assignments</DialogDescription>
              </DialogHeader>
              <form onSubmit={handleCreateUser} className="space-y-4">
                <div className="grid grid-cols-2 gap-4">
                  <div className="space-y-2">
                    <Label htmlFor="username">Username *</Label>
                    <Input
                      id="username"
                      value={newUserData.username}
                      onChange={(e) => setNewUserData({ ...newUserData, username: e.target.value })}
                      placeholder="e.g. scanner01"
                      required
                    />
                  </div>
                  <div className="space-y-2">
                    <Label htmlFor="name">Full Name *</Label>
                    <Input
                      id="name"
                      value={newUserData.name}
                      onChange={(e) => setNewUserData({ ...newUserData, name: e.target.value })}
                      placeholder="e.g. John Doe"
                      required
                    />
                  </div>
                </div>
                <div className="space-y-2">
                  <Label htmlFor="email">Email *</Label>
                  <Input
                    id="email"
                    type="email"
                    value={newUserData.email}
                    onChange={(e) => setNewUserData({ ...newUserData, email: e.target.value })}
                    placeholder="scanner@example.com"
                    required
                  />
                </div>
                <div className="space-y-2">
                  <Label htmlFor="password">Password *</Label>
                  <Input
                    id="password"
                    type="password"
                    value={newUserData.password}
                    onChange={(e) => setNewUserData({ ...newUserData, password: e.target.value })}
                    placeholder="Min. 8 characters"
                    required
                    minLength={8}
                  />
                </div>
                <div className="space-y-2">
                  <Label htmlFor="role">Role</Label>
                  <Select value={newUserData.role} onValueChange={(v) => setNewUserData({ ...newUserData, role: v })}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="scanner_operator">Scanner Operator</SelectItem>
                      <SelectItem value="lead_scanner">Lead Scanner</SelectItem>
                      <SelectItem value="scanner_supervisor">Supervisor</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div className="flex justify-end gap-2 pt-2">
                  <Button type="button" variant="outline" onClick={() => setShowCreateUserDialog(false)}>Cancel</Button>
                  <Button type="submit" disabled={isSubmitting}>
                    {isSubmitting ? <><Loader2 className="h-4 w-4 animate-spin mr-2" />Creating...</> : 'Create User'}
                  </Button>
                </div>
              </form>
            </DialogContent>
          </Dialog>
        </div>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Scanner Users</CardTitle>
          <CardDescription>
            {scannerUsers.length === 0
              ? 'No scanner users found. Add your first scanner user above.'
              : `${scannerUsers.length} scanner user${scannerUsers.length !== 1 ? 's' : ''} in the system.`}
          </CardDescription>
        </CardHeader>
        <CardContent>
          {scannerUsers.length === 0 ? (
            <div className="flex flex-col items-center justify-center py-12 text-center">
              <Scan className="h-12 w-12 text-muted-foreground mb-4" />
              <h3 className="text-lg font-semibold mb-2">No Scanner Users Yet</h3>
              <p className="text-muted-foreground mb-4">Create scanner user accounts to allow staff to scan tickets at events.</p>
              <Button onClick={() => setShowCreateUserDialog(true)}>
                <UserPlus className="h-4 w-4 mr-2" />Add First Scanner User
              </Button>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full">
                <thead className="border-b">
                  <tr>
                    <th className="text-left p-4 font-medium">Username</th>
                    <th className="text-left p-4 font-medium">Name</th>
                    <th className="text-left p-4 font-medium">Email</th>
                    <th className="text-left p-4 font-medium">Role</th>
                    <th className="text-left p-4 font-medium">Status</th>
                    <th className="text-left p-4 font-medium">Last Login</th>
                    <th className="text-left p-4 font-medium">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {scannerUsers.map((user) => (
                    <tr key={user.id} className="border-b hover:bg-muted/50 transition-colors">
                      <td className="p-4 font-mono text-sm">{user.username}</td>
                      <td className="p-4">{user.name}</td>
                      <td className="p-4 text-sm text-muted-foreground">{user.email}</td>
                      <td className="p-4">{getRoleBadge(user.role)}</td>
                      <td className="p-4">{getStatusBadge(user.status)}</td>
                      <td className="p-4 text-sm text-muted-foreground">
                        {user.last_login ? new Date(user.last_login).toLocaleDateString() : 'Never'}
                      </td>
                      <td className="p-4">
                        <div className="flex gap-2">
                          <Button variant="outline" size="sm" onClick={() => toast({ title: 'Feature coming soon', description: 'Edit scanner user functionality will be available soon.' })}>
                            Edit
                          </Button>
                          <Button variant="outline" size="sm" onClick={() => toast({ title: 'Feature coming soon', description: 'Reset password functionality will be available soon.' })}>
                            Reset Password
                          </Button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
};

export default AdminScannerUserManagementPage;
