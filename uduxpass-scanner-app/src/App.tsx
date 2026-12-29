import { useEffect } from "react";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import NotFound from "@/pages/NotFound";
import { Route, Switch, Redirect, useLocation } from "wouter";
import { toast } from "sonner";
import { syncOfflineQueue } from "@/lib/offlineSync";
import ErrorBoundary from "./components/ErrorBoundary";
import { ThemeProvider } from "./contexts/ThemeContext";
import { AuthProvider, useAuth } from "./contexts/AuthContext";
import { ValidationResultProvider } from "./contexts/ValidationResultContext";
import Login from "./pages/Login";
import Dashboard from "./pages/Dashboard";
import Scanner from "./pages/Scanner";
import ValidationSuccess from "./pages/ValidationSuccess";
import ValidationError from "./pages/ValidationError";
import CreateSession from "./pages/CreateSession";
import SessionHistory from "./pages/SessionHistory";
import OfflineConflicts from "./pages/OfflineConflicts";

function ProtectedRoute({ component: Component }: { component: React.ComponentType }) {
  const { isAuthenticated, isLoading } = useAuth();
  if (isLoading) {
    return (
      <div className="min-h-screen flex items-center justify-center">
        <div className="text-center">
          <div className="animate-spin rounded-full h-12 w-12 border-b-2 border-primary mx-auto mb-4"></div>
          <p className="text-muted-foreground">Loading...</p>
        </div>
      </div>
    );
  }
  if (!isAuthenticated) return <Redirect to="/login" />;
  return <Component />;
}

const DashboardPage = () => <ProtectedRoute component={Dashboard} />;
const CreateSessionPage = () => <ProtectedRoute component={CreateSession} />;
const SessionHistoryPage = () => <ProtectedRoute component={SessionHistory} />;
const OfflineConflictsPage = () => <ProtectedRoute component={OfflineConflicts} />;

function Router() {
  const [path] = useLocation();
  const { scanner } = useAuth();
  if (path === '/scan' || path === '/validation-success' || path === '/validation-error') {
    const screen = path === '/scan' ? Scanner :
      path === '/validation-success' ? ValidationSuccess : ValidationError;
    return (
      <ValidationResultProvider key={scanner?.id}>
        <ProtectedRoute component={screen} />
      </ValidationResultProvider>
    );
  }
  return (
    <Switch>
      <Route path="/" component={() => <Redirect to="/dashboard" />} />
      <Route path="/login" component={Login} />
      <Route path="/dashboard" component={DashboardPage} />
      <Route path="/create-session" component={CreateSessionPage} />
      <Route path="/history" component={SessionHistoryPage} />
      <Route path="/conflicts" component={OfflineConflictsPage} />
      <Route path="/404" component={NotFound} />
      <Route component={NotFound} />
    </Switch>
  );
}

function OfflineReconciliation() {
  const { scanner, isLoading } = useAuth();
  useEffect(() => {
    if (isLoading || !scanner?.id) return;
    const reconcile = async () => {
      const summary = await syncOfflineQueue().catch(() => null);
      if (!summary) {
        toast.error('Cannot check offline scans. Keep this device for supervisor review.');
        return;
      }
      if (summary.failed > 0 && !summary.conflicts) {
        toast.warning('Some offline scans still need attention. Review them on the dashboard.');
      }
      if (summary.conflicts > 0) {
        toast.error(
          `${summary.conflicts} offline admission conflict${summary.conflicts === 1 ? "" : "s"} need review. Check the dashboard.`,
          { duration: 12000 },
        );
      }
    };
    void reconcile();
    const onOnline = () => { void reconcile(); };
    window.addEventListener("online", onOnline);
    return () => window.removeEventListener("online", onOnline);
  }, [isLoading, scanner?.id]);
  return null;
}

function App() {
  return (
    <ErrorBoundary>
      <ThemeProvider defaultTheme="dark">
        <AuthProvider>
          <TooltipProvider>
            <Toaster />
            <OfflineReconciliation />
            <Router />
          </TooltipProvider>
        </AuthProvider>
      </ThemeProvider>
    </ErrorBoundary>
  );
}

export default App;
