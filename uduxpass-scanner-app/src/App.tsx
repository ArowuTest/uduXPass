import { useEffect } from "react";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import NotFound from "@/pages/NotFound";
import { Route, Switch, Redirect } from "wouter";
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
const ScannerPage = () => <ProtectedRoute component={Scanner} />;
const ValidationSuccessPage = () => <ProtectedRoute component={ValidationSuccess} />;
const ValidationErrorPage = () => <ProtectedRoute component={ValidationError} />;
const CreateSessionPage = () => <ProtectedRoute component={CreateSession} />;
const SessionHistoryPage = () => <ProtectedRoute component={SessionHistory} />;
const OfflineConflictsPage = () => <ProtectedRoute component={OfflineConflicts} />;

function Router() {
  return (
    <Switch>
      <Route path="/" component={() => <Redirect to="/dashboard" />} />
      <Route path="/login" component={Login} />
      <Route path="/dashboard" component={DashboardPage} />
      <Route path="/scan" component={ScannerPage} />
      <Route path="/validation-success" component={ValidationSuccessPage} />
      <Route path="/validation-error" component={ValidationErrorPage} />
      <Route path="/create-session" component={CreateSessionPage} />
      <Route path="/history" component={SessionHistoryPage} />
      <Route path="/conflicts" component={OfflineConflictsPage} />
      <Route path="/404" component={NotFound} />
      <Route component={NotFound} />
    </Switch>
  );
}

function App() {
  useEffect(() => {
    const reconcile = async () => {
      const summary = await syncOfflineQueue();
      if (summary.conflicts > 0) {
        toast.error(
          `${summary.conflicts} offline admission conflict${summary.conflicts === 1 ? "" : "s"} require review. Open /conflicts.`,
          { duration: 12000 },
        );
      }
    };
    void reconcile();
    const onOnline = () => { void reconcile(); };
    window.addEventListener("online", onOnline);
    return () => window.removeEventListener("online", onOnline);
  }, []);

  return (
    <ErrorBoundary>
      <ThemeProvider defaultTheme="dark">
        <AuthProvider>
          <ValidationResultProvider>
            <TooltipProvider>
              <Toaster />
              <Router />
            </TooltipProvider>
          </ValidationResultProvider>
        </AuthProvider>
      </ThemeProvider>
    </ErrorBoundary>
  );
}

export default App;
