import React, { useEffect } from 'react'
import { useNavigate } from 'react-router-dom'

// This page has been consolidated into AdminScannerUserManagementPage.
// Redirect any direct navigations to the correct route.
const AdminScannerManagementPage: React.FC = () => {
  const navigate = useNavigate()
  useEffect(() => {
    navigate('/admin/scanner-users', { replace: true })
  }, [navigate])
  return null
}

export default AdminScannerManagementPage
