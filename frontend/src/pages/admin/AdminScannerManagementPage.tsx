import React, { useEffect } from 'react'
import { useLocation } from 'wouter'

// This page has been consolidated into AdminScannerUserManagementPage.
// Redirect any direct navigations to the correct route.
const AdminScannerManagementPage: React.FC = () => {
  const [, setLocation] = useLocation()
  useEffect(() => {
    setLocation('/admin/scanner-users')
  }, [setLocation])
  return null
}

export default AdminScannerManagementPage
