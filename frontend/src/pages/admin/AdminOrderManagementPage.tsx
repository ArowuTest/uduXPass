import React, { useState, useEffect } from 'react'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { 
  ShoppingCart,
  Search,
  Filter,
  Eye,
  Download,
  RefreshCw,
  Clock,
  CheckCircle,
  XCircle,
  CreditCard,
  Mail,
  Phone,
  MoreHorizontal
} from 'lucide-react'

// TypeScript interfaces - matching backend snake_case fields
interface Order {
  id: string
  code: string
  orderCode?: string // alias
  customer_first_name: string
  customer_last_name: string
  customer_email: string
  customer_phone?: string
  customerName?: string // computed
  customerEmail?: string // alias
  event_title?: string
  eventName?: string // alias
  total_amount: number
  totalAmount?: number // alias
  status: 'pending' | 'confirmed' | 'completed' | 'cancelled' | 'refunded' | 'paid'
  paymentStatus?: 'pending' | 'paid' | 'failed' | 'refunded'
  payment_method?: string
  paymentMethod?: string
  payment_reference?: string
  paymentReference?: string
  paid_at?: string
  paymentDate?: string
  created_at: string
  createdAt?: string
  ticketQuantity?: number
  ticketTier?: string
}

const AdminOrderManagementPage: React.FC = () => {
  const [orders, setOrders] = useState<Order[]>([])
  const [filteredOrders, setFilteredOrders] = useState<Order[]>([])
  const [isLoading, setIsLoading] = useState<boolean>(true)
  const [searchTerm, setSearchTerm] = useState<string>('')
  const [statusFilter, setStatusFilter] = useState<string>('all')
  const [paymentFilter, setPaymentFilter] = useState<string>('all')
  const [selectedOrder, setSelectedOrder] = useState<Order | null>(null)
  const [showOrderDialog, setShowOrderDialog] = useState<boolean>(false)
  const [isExporting, setIsExporting] = useState<boolean>(false)
  const [currentPage, setCurrentPage] = useState<number>(1)
  const [totalPages, setTotalPages] = useState<number>(1)
  const [totalOrderCount, setTotalOrderCount] = useState<number>(0)

  useEffect(() => {
    fetchOrders(1)
  }, [])

  useEffect(() => {
    filterOrders()
  }, [orders, searchTerm, statusFilter, paymentFilter])

  const fetchOrders = async (page: number = 1): Promise<void> => {
    setIsLoading(true)
    try {
      const adminToken = localStorage.getItem('adminToken')
      const response = await fetch(`/v1/admin/orders?limit=100&page=${page}`, {
        headers: {
          'Authorization': `Bearer ${adminToken}`,
          'Content-Type': 'application/json'
        }
      })
      
      if (response.ok) {
        const result: { data: { orders: any[], pagination: any }, success: boolean } = await response.json()
        const rawOrders = result.data?.orders || []
        const pag = result.data?.pagination
        if (pag) {
          setCurrentPage(pag.page || page)
          setTotalPages(pag.total_pages || 1)
          setTotalOrderCount(pag.total || rawOrders.length)
        }
        // Map backend snake_case to frontend camelCase
        const mappedOrders: Order[] = rawOrders.map((o: any) => ({
          ...o,
          orderCode: o.code,
          customerName: `${o.customer_first_name || ''} ${o.customer_last_name || ''}`.trim() || o.customer_email,
          customerEmail: o.customer_email,
          eventName: o.event_title || 'N/A',
          totalAmount: o.total_amount,
          paymentStatus: o.status === 'paid' ? 'paid' : 'pending',
          status: o.status === 'paid' ? 'completed' : o.status,
          paymentMethod: o.payment_method,
          paymentReference: o.payment_reference,
          paymentDate: o.paid_at,
          createdAt: o.created_at,
        }))
        setOrders(mappedOrders)
      }
    } catch (error) {
      console.error('Failed to fetch orders:', error)
    } finally {
      setIsLoading(false)
    }
  }

  const filterOrders = (): void => {
    let filtered = orders

    if (searchTerm) {
      filtered = filtered.filter(order => 
        (order.orderCode || '').toLowerCase().includes(searchTerm.toLowerCase()) ||
        (order.customerName || '').toLowerCase().includes(searchTerm.toLowerCase()) ||
        (order.customerEmail || '').toLowerCase().includes(searchTerm.toLowerCase()) ||
        (order.eventName || '').toLowerCase().includes(searchTerm.toLowerCase())
      )
    }

    if (statusFilter !== 'all') {
      filtered = filtered.filter(order => order.status === statusFilter)
    }

    if (paymentFilter !== 'all') {
      filtered = filtered.filter(order => order.paymentStatus === paymentFilter)
    }

    setFilteredOrders(filtered)
  }

  const handleViewOrder = async (orderId: string): Promise<void> => {
    try {
      const adminToken = localStorage.getItem('adminToken')
      const response = await fetch(`/v1/admin/orders/${orderId}`, {
        headers: {
          'Authorization': `Bearer ${adminToken}`,
          'Content-Type': 'application/json'
        }
      })
      
      if (response.ok) {
        const result: { data: Order } = await response.json()
        const raw = result.data as any
        const mapped: Order = {
          ...raw,
          orderCode: raw.code,
          customerName: `${raw.customer_first_name || ''} ${raw.customer_last_name || ''}`.trim() || raw.customer_email,
          customerEmail: raw.customer_email,
          eventName: raw.event_title || 'N/A',
          totalAmount: raw.total_amount,
          paymentStatus: raw.status === 'paid' ? 'paid' : 'pending',
          status: raw.status === 'paid' ? 'completed' : raw.status,
          paymentMethod: raw.payment_method,
          paymentReference: raw.payment_reference,
          paymentDate: raw.paid_at,
          createdAt: raw.created_at,
        }
        setSelectedOrder(mapped)
        setShowOrderDialog(true)
      }
    } catch (error) {
      console.error('Failed to fetch order details:', error)
    }
  }

  const handleUpdateOrderStatus = async (orderId: string, newStatus: string): Promise<void> => {
    try {
      const adminToken = localStorage.getItem('adminToken')
      // When marking as completed/paid, use the confirm-payment endpoint which also generates tickets
      const isPaymentConfirmation = newStatus === 'completed' || newStatus === 'paid'
      const url = isPaymentConfirmation
        ? `/v1/admin/orders/${orderId}/confirm-payment`
        : `/v1/admin/orders/${orderId}`
      const method = isPaymentConfirmation ? 'POST' : 'PUT'
      const body = isPaymentConfirmation
        ? JSON.stringify({ payment_reference: `MANUAL-${Date.now()}`, amount: 0 })
        : JSON.stringify({ status: newStatus })
      const response = await fetch(url, {
        method,
        headers: {
          'Authorization': `Bearer ${adminToken}`,
          'Content-Type': 'application/json'
        },
        body
      })
      
      if (response.ok) {
        fetchOrders(currentPage)
        alert(isPaymentConfirmation ? 'Payment confirmed and tickets generated!' : 'Order status updated successfully!')
      } else {
        const errData = await response.json().catch(() => ({}))
        alert('Failed to update order: ' + (errData.error || response.statusText))
      }
    } catch (error) {
      console.error('Failed to update order status:', error)
      alert('An error occurred while updating order status.')
    }
  }

  const handleExportOrders = async (): Promise<void> => {
    setIsExporting(true)
    try {
      const adminToken = localStorage.getItem('adminToken')
      const response = await fetch('/v1/admin/orders/export', {
        headers: {
          'Authorization': `Bearer ${adminToken}`
        }
      })
      
      if (response.ok) {
        const blob = await response.blob()
        const url = window.URL.createObjectURL(blob)
        const a = document.createElement('a')
        a.href = url
        a.download = `orders-export-${new Date().toISOString().split('T')[0]}.csv`
        a.click()
        window.URL.revokeObjectURL(url)
        alert('Orders exported successfully!')
      } else {
        alert('Failed to export orders')
      }
    } catch (error) {
      console.error('Export failed:', error)
      alert('An error occurred while exporting orders.')
    } finally {
      setIsExporting(false)
    }
  }

  const handleRefundOrder = async (orderId: string): Promise<void> => {
    if (confirm('Are you sure you want to refund this order? This action cannot be undone.')) {
      try {
        const adminToken = localStorage.getItem('adminToken')
        const response = await fetch(`/v1/admin/orders/${orderId}/refund`, {
          method: 'POST',
          headers: {
            'Authorization': `Bearer ${adminToken}`,
            'Content-Type': 'application/json'
          }
        })
        
        if (response.ok) {
          fetchOrders(currentPage)
          alert('Order refunded successfully!')
        } else {
          alert('Failed to refund order')
        }
      } catch (error) {
        console.error('Failed to refund order:', error)
        alert('An error occurred while processing the refund.')
      }
    }
  }

  const handleCancelOrder = async (orderId: string): Promise<void> => {
    if (confirm('Are you sure you want to cancel this order?')) {
      try {
        const adminToken = localStorage.getItem('adminToken')
        const response = await fetch(`/v1/admin/orders/${orderId}/cancel`, {
          method: 'POST',
          headers: {
            'Authorization': `Bearer ${adminToken}`,
            'Content-Type': 'application/json'
          }
        })
        
        if (response.ok) {
          fetchOrders(currentPage)
          alert('Order cancelled successfully!')
        } else {
          alert('Failed to cancel order')
        }
      } catch (error) {
        console.error('Failed to cancel order:', error)
        alert('An error occurred while cancelling the order.')
      }
    }
  }

  const formatCurrency = (amount: number): string => {
    return new Intl.NumberFormat('en-NG', {
      style: 'currency',
      currency: 'NGN'
    }).format(amount || 0)
  }

  const formatDate = (dateString: string): string => {
    if (!dateString) return 'N/A'
    return new Date(dateString).toLocaleDateString('en-NG', {
      year: 'numeric',
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit'
    })
  }

  const getStatusBadge = (status: string): JSX.Element => {
    const statusConfig: Record<string, { color: string; label: string }> = {
      pending: { color: 'bg-yellow-100 text-yellow-800', label: 'Pending' },
      confirmed: { color: 'bg-blue-100 text-blue-800', label: 'Confirmed' },
      completed: { color: 'bg-green-100 text-green-800', label: 'Completed' },
      cancelled: { color: 'bg-red-100 text-red-800', label: 'Cancelled' },
      refunded: { color: 'bg-purple-100 text-purple-800', label: 'Refunded' }
    }
    
    const config = statusConfig[status] || { color: 'bg-gray-100 text-gray-800', label: status || 'Unknown' }
    return (
      <span className={`inline-flex items-center px-2.5 py-0.5 rounded-full text-xs font-medium ${config.color}`}>
        {config.label}
      </span>
    )
  }

  const getPaymentStatusBadge = (status?: string): JSX.Element => {
    const statusConfig: Record<string, { color: string; label: string }> = {
      paid: { color: 'bg-green-100 text-green-800', label: 'Paid' },
      pending: { color: 'bg-yellow-100 text-yellow-800', label: 'Pending' },
      failed: { color: 'bg-red-100 text-red-800', label: 'Failed' },
      refunded: { color: 'bg-purple-100 text-purple-800', label: 'Refunded' }
    }
    
    const config = statusConfig[status || ''] || { color: 'bg-gray-100 text-gray-800', label: status || 'Unknown' }
    return (
      <span className={`inline-flex items-center px-2.5 py-0.5 rounded-full text-xs font-medium ${config.color}`}>
        {config.label}
      </span>
    )
  }

  // Summary stats from loaded orders
  const totalRevenue = orders.reduce((sum, o) => sum + (o.totalAmount || 0), 0)
  const completedOrders = orders.filter(o => o.status === 'completed').length
  const pendingOrders = orders.filter(o => o.status === 'pending').length

  return (
    <div className="space-y-6 p-6">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-3xl font-bold">Order Management</h1>
          <p className="text-muted-foreground">Manage and track customer orders</p>
        </div>
        <div className="flex items-center space-x-2">
          <Button variant="outline" onClick={() => fetchOrders(currentPage)}>
            <RefreshCw className="h-4 w-4 mr-2" />
            Refresh
          </Button>
          <Button variant="outline" onClick={handleExportOrders} disabled={isExporting}>
            <Download className="h-4 w-4 mr-2" />
            {isExporting ? 'Exporting...' : 'Export CSV'}
          </Button>
        </div>
      </div>

      {/* Summary Cards */}
      <div className="grid gap-4 md:grid-cols-4">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Total Orders</CardTitle>
            <ShoppingCart className="h-4 w-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold">{totalOrderCount || orders.length}</div>
            <p className="text-xs text-muted-foreground">This page: {orders.length}</p>
          </CardContent>
        </Card>
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Revenue (Page)</CardTitle>
            <CreditCard className="h-4 w-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold">{formatCurrency(totalRevenue)}</div>
            <p className="text-xs text-muted-foreground">From loaded orders</p>
          </CardContent>
        </Card>
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Completed</CardTitle>
            <CheckCircle className="h-4 w-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold">{completedOrders}</div>
            <p className="text-xs text-muted-foreground">Fulfilled orders</p>
          </CardContent>
        </Card>
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Pending</CardTitle>
            <Clock className="h-4 w-4 text-muted-foreground" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold">{pendingOrders}</div>
            <p className="text-xs text-muted-foreground">Awaiting processing</p>
          </CardContent>
        </Card>
      </div>

      {/* Filters */}
      <Card>
        <CardContent className="pt-6">
          <div className="flex flex-col md:flex-row gap-4">
            <div className="flex-1">
              <div className="relative">
                <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
                <Input
                  placeholder="Search by order code, customer, or event..."
                  value={searchTerm}
                  onChange={(e) => setSearchTerm(e.target.value)}
                  className="pl-10"
                />
              </div>
            </div>
            <Select value={statusFilter} onValueChange={setStatusFilter}>
              <SelectTrigger className="w-full md:w-48">
                <Filter className="h-4 w-4 mr-2" />
                <SelectValue placeholder="Order Status" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Statuses</SelectItem>
                <SelectItem value="pending">Pending</SelectItem>
                <SelectItem value="confirmed">Confirmed</SelectItem>
                <SelectItem value="completed">Completed</SelectItem>
                <SelectItem value="cancelled">Cancelled</SelectItem>
                <SelectItem value="refunded">Refunded</SelectItem>
              </SelectContent>
            </Select>
            <Select value={paymentFilter} onValueChange={setPaymentFilter}>
              <SelectTrigger className="w-full md:w-48">
                <SelectValue placeholder="Payment Status" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Payments</SelectItem>
                <SelectItem value="paid">Paid</SelectItem>
                <SelectItem value="pending">Pending</SelectItem>
                <SelectItem value="failed">Failed</SelectItem>
                <SelectItem value="refunded">Refunded</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </CardContent>
      </Card>

      {/* Orders Table */}
      <Card>
        <CardHeader>
          <CardTitle>Orders ({filteredOrders.length}{totalOrderCount > orders.length ? ` of ${totalOrderCount} total` : ''})</CardTitle>
          <CardDescription>
            Manage customer orders and track payments
          </CardDescription>
        </CardHeader>
        <CardContent className="p-0">
          {isLoading ? (
            <div className="flex items-center justify-center py-12">
              <RefreshCw className="h-6 w-6 animate-spin text-muted-foreground" />
              <span className="ml-2 text-muted-foreground">Loading orders...</span>
            </div>
          ) : (
            <>
              <div className="overflow-x-auto">
                <table className="w-full">
                  <thead className="border-b">
                    <tr>
                      <th className="text-left p-4">Order</th>
                      <th className="text-left p-4">Customer</th>
                      <th className="text-left p-4">Event</th>
                      <th className="text-left p-4">Amount</th>
                      <th className="text-left p-4">Status</th>
                      <th className="text-left p-4">Payment</th>
                      <th className="text-left p-4">Date</th>
                      <th className="text-left p-4">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {filteredOrders.length === 0 ? (
                      <tr>
                        <td colSpan={8} className="text-center py-12 text-muted-foreground">
                          No orders found
                        </td>
                      </tr>
                    ) : (
                      filteredOrders.map((order) => (
                        <tr key={order.id} className="border-b hover:bg-muted/30">
                          <td className="p-4">
                            <div>
                              <div className="font-medium font-mono text-sm">{order.orderCode || order.code}</div>
                              {order.ticketQuantity && (
                                <div className="text-xs text-muted-foreground">
                                  {order.ticketQuantity} ticket{order.ticketQuantity > 1 ? 's' : ''}
                                </div>
                              )}
                            </div>
                          </td>
                          <td className="p-4">
                            <div className="space-y-1">
                              <div className="font-medium">{order.customerName}</div>
                              <div className="text-sm text-muted-foreground flex items-center">
                                <Mail className="h-3 w-3 mr-1" />
                                {order.customerEmail}
                              </div>
                              {order.customer_phone && (
                                <div className="text-sm text-muted-foreground flex items-center">
                                  <Phone className="h-3 w-3 mr-1" />
                                  {order.customer_phone}
                                </div>
                              )}
                            </div>
                          </td>
                          <td className="p-4">
                            <div>
                              <div className="font-medium">{order.eventName}</div>
                              {order.ticketTier && (
                                <div className="text-sm text-muted-foreground">{order.ticketTier}</div>
                              )}
                            </div>
                          </td>
                          <td className="p-4">
                            <div className="font-medium">{formatCurrency(order.totalAmount || order.total_amount)}</div>
                          </td>
                          <td className="p-4">{getStatusBadge(order.status)}</td>
                          <td className="p-4">{getPaymentStatusBadge(order.paymentStatus)}</td>
                          <td className="p-4">
                            <div className="text-sm">
                              {formatDate(order.createdAt || order.created_at)}
                            </div>
                          </td>
                          <td className="p-4">
                            <div className="flex items-center space-x-2">
                              <Button 
                                variant="ghost" 
                                size="sm"
                                onClick={() => handleViewOrder(order.id)}
                              >
                                <Eye className="h-4 w-4" />
                              </Button>
                              <Select onValueChange={(value) => {
                                if (value === 'refund') {
                                  handleRefundOrder(order.id)
                                } else if (value === 'cancel') {
                                  handleCancelOrder(order.id)
                                } else {
                                  handleUpdateOrderStatus(order.id, value)
                                }
                              }}>
                                <SelectTrigger className="w-8 h-8 p-0">
                                  <MoreHorizontal className="h-4 w-4" />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="confirmed">Mark Confirmed</SelectItem>
                                  <SelectItem value="completed">Mark Completed</SelectItem>
                                  <SelectItem value="cancel">Cancel Order</SelectItem>
                                  {order.paymentStatus === 'paid' && (
                                    <SelectItem value="refund">Process Refund</SelectItem>
                                  )}
                                </SelectContent>
                              </Select>
                            </div>
                          </td>
                        </tr>
                      ))
                    )}
                  </tbody>
                </table>
              </div>
              {/* Pagination Controls */}
              {totalPages > 1 && (
                <div className="flex items-center justify-between px-4 py-3 border-t">
                  <p className="text-sm text-muted-foreground">
                    Page {currentPage} of {totalPages} &mdash; {totalOrderCount} total orders
                  </p>
                  <div className="flex items-center space-x-2">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={currentPage <= 1}
                      onClick={() => fetchOrders(currentPage - 1)}
                    >
                      Previous
                    </Button>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={currentPage >= totalPages}
                      onClick={() => fetchOrders(currentPage + 1)}
                    >
                      Next
                    </Button>
                  </div>
                </div>
              )}
            </>
          )}
        </CardContent>
      </Card>

      {/* Order Details Dialog */}
      <Dialog open={showOrderDialog} onOpenChange={setShowOrderDialog}>
        <DialogContent className="max-w-2xl">
          <DialogHeader>
            <DialogTitle>Order Details</DialogTitle>
            <DialogDescription>
              Complete information about the selected order
            </DialogDescription>
          </DialogHeader>
          
          {selectedOrder && (
            <div className="space-y-6">
              <div className="flex items-center justify-between">
                <div>
                  <h3 className="text-lg font-semibold">Order {selectedOrder.orderCode || selectedOrder.code}</h3>
                  <p className="text-muted-foreground">{formatDate(selectedOrder.createdAt || selectedOrder.created_at)}</p>
                </div>
                <div className="text-right space-y-1">
                  {getStatusBadge(selectedOrder.status)}
                  <div>{getPaymentStatusBadge(selectedOrder.paymentStatus)}</div>
                </div>
              </div>

              <Tabs defaultValue="details" className="w-full">
                <TabsList className="grid w-full grid-cols-3">
                  <TabsTrigger value="details">Order Details</TabsTrigger>
                  <TabsTrigger value="customer">Customer Info</TabsTrigger>
                  <TabsTrigger value="payment">Payment Info</TabsTrigger>
                </TabsList>
                
                <TabsContent value="details" className="space-y-4">
                  <div className="grid gap-4 md:grid-cols-2">
                    <div>
                      <Label>Event</Label>
                      <p className="text-sm font-medium">{selectedOrder.eventName}</p>
                    </div>
                    <div>
                      <Label>Ticket Tier</Label>
                      <p className="text-sm">{selectedOrder.ticketTier || 'N/A'}</p>
                    </div>
                    <div>
                      <Label>Quantity</Label>
                      <p className="text-sm">{selectedOrder.ticketQuantity || 'N/A'}</p>
                    </div>
                    <div>
                      <Label>Total Amount</Label>
                      <p className="text-sm font-medium">{formatCurrency(selectedOrder.totalAmount || selectedOrder.total_amount)}</p>
                    </div>
                  </div>
                </TabsContent>
                
                <TabsContent value="customer" className="space-y-4">
                  <div className="grid gap-4 md:grid-cols-2">
                    <div>
                      <Label>Name</Label>
                      <p className="text-sm">{selectedOrder.customerName}</p>
                    </div>
                    <div>
                      <Label>Email</Label>
                      <p className="text-sm">{selectedOrder.customerEmail || selectedOrder.customer_email}</p>
                    </div>
                    <div>
                      <Label>Phone</Label>
                      <p className="text-sm">{selectedOrder.customer_phone || 'Not provided'}</p>
                    </div>
                  </div>
                </TabsContent>
                
                <TabsContent value="payment" className="space-y-4">
                  <div className="grid gap-4 md:grid-cols-2">
                    <div>
                      <Label>Payment Method</Label>
                      <p className="text-sm">{selectedOrder.paymentMethod || selectedOrder.payment_method || 'Not specified'}</p>
                    </div>
                    <div>
                      <Label>Payment Reference</Label>
                      <p className="text-sm">{selectedOrder.paymentReference || selectedOrder.payment_reference || 'Not available'}</p>
                    </div>
                    <div>
                      <Label>Payment Date</Label>
                      <p className="text-sm">
                        {(selectedOrder.paymentDate || selectedOrder.paid_at) ? formatDate(selectedOrder.paymentDate || selectedOrder.paid_at!) : 'Not paid'}
                      </p>
                    </div>
                  </div>
                </TabsContent>
              </Tabs>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}

export default AdminOrderManagementPage
