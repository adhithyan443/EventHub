import { Routes, Route, Navigate } from "react-router-dom";

import LoginPage from "../pages/auth/LoginPage";
import RegisterPage from "../pages/auth/RegisterPage";
import OtpPage from "../pages/auth/OtpPage";
import OAuthCallbackPage from "../pages/auth/OAuthCallbackPage";
import ForgotPasswordPage from "../pages/auth/ForgotPasswordPage";
import ResetPasswordPage from "../pages/auth/ResetPasswordPage";
import DiscoverEventsPage from "../pages/events/DiscoverEventsPage";
import CategoriesPage from "../pages/events/CategoriesPage";
import CustomerEventDetailsPage from "../pages/events/CustomerEventDetailsPage";
import SeatSelectionPage from "../pages/events/SeatSelectionPage";
import CheckoutPage from "../pages/events/CheckoutPage";
import ProfilePage from "../pages/profile/ProfilePage";
import BecomeOrganizerPage from "../pages/organizer/BecomeOrganizerPage";
import OrganizerStatusPage from "../pages/organizer/OrganizerStatusPage";
import MyBookingsPage from "../pages/bookings/MyBookingsPage";
import BookingDetailsPage from "../pages/bookings/BookingDetailsPage";
import TicketPage from "../pages/bookings/TicketPage";

// Admin UI Components
import ProtectedRoute from "../components/auth/ProtectedRoute";
import AdminLayout from "../components/admin/AdminLayout";
import AdminDashboardPage from "../pages/admin/AdminDashboardPage";
import AdminApplicationsPage from "../pages/admin/AdminApplicationsPage";
import AdminOrganizersPage from "../pages/admin/AdminOrganizersPage";
import AdminUsersPage from "../pages/admin/AdminUsersPage";
import AdminEventsPage from "../pages/admin/AdminEventsPage";
import AdminBookingsPage from "../pages/admin/AdminBookingsPage";
import AdminAttendeesPage from "../pages/admin/AdminAttendeesPage";
import AdminPaymentsPage from "../pages/admin/AdminPaymentsPage";
import AdminSettlementsPage from "../pages/admin/AdminSettlementsPage";
import AdminLedgerPage from "../pages/admin/AdminLedgerPage";
import AdminPricingTaxPage from "../pages/admin/AdminPricingTaxPage";
import AdminProfilePage from "../pages/admin/AdminProfilePage";
import AdminSystemMonitoringPage from "../pages/admin/AdminSystemMonitoringPage";
import AdminCategoriesPage from "../pages/admin/AdminCategoriesPage";
import AdminReportsPage from "../pages/admin/AdminReportsPage";
import VenueDemoPage from "../pages/venue/VenueDemoPage";

// Organizer UI Components
import OrganizerLayout from "../components/organizer/OrganizerLayout";
import OrganizerDashboardPage from "../pages/organizer/OrganizerDashboardPage";
import CreateEventStep1BasicInfoPage from "../pages/organizer/create-event/CreateEventStep1BasicInfoPage";
import CreateEventStep2DetailsPage from "../pages/organizer/create-event/CreateEventStep2DetailsPage";
import CreateEventStep3TicketSelectionPage from "../pages/organizer/create-event/CreateEventStep3TicketSelectionPage";
import CreateEventTicketTypesPage from "../pages/organizer/create-event/CreateEventTicketTypesPage";
import CreateEventSeatConfigurationPage from "../pages/organizer/create-event/CreateEventSeatConfigurationPage";
import CreateEventReviewPublishPage from "../pages/organizer/create-event/CreateEventReviewPublishPage";
import OrganizerPlaceholderPage from "../pages/organizer/OrganizerPlaceholderPage";
import OrganizerProfilePage from "../pages/organizer/OrganizerProfilePage";
import MyEventsPage from "../pages/organizer/MyEventsPage";
import EventDetailsPage from "../pages/organizer/EventDetailsPage";
import EditEventPage from "../pages/organizer/EditEventPage";
import OrganizerPaymentsPage from "../pages/organizer/OrganizerPaymentsPage";
import OrganizerSettlementsPage from "../pages/organizer/OrganizerSettlementsPage";
import OrganizerBookingsPage from "../pages/organizer/OrganizerBookingsPage";
import OrganizerAttendeesPage from "../pages/organizer/OrganizerAttendeesPage";
import OrganizerReportsPage from "../pages/organizer/OrganizerReportsPage";
import ScanTicketsPage from "../pages/organizer/ScanTicketsPage";


export default function AppRoutes() {
    return (
        <Routes>
            {/* Authentication */}
            <Route path="/login" element={<LoginPage />} />
            <Route path="/register" element={<RegisterPage />} />
            <Route path="/verify-otp" element={<OtpPage />} />
            <Route path="/forgot-password" element={<ForgotPasswordPage />} />
            <Route path="/reset-password" element={<ResetPasswordPage />} />

            <Route path="/demo" element={<VenueDemoPage />} />

            {/* Google OAuth callback */}
            <Route
                path="/oauth/callback"
                element={<OAuthCallbackPage />}
            />

            {/* Default application entry route redirects to /login */}
            <Route path="/" element={<Navigate to="/login" replace />} />

            {/* Preserved User Index / Events Discovery Routes */}
            <Route path="/events" element={<DiscoverEventsPage />} />
            <Route path="/categories" element={<CategoriesPage />} />
            <Route path="/users" element={<DiscoverEventsPage />} />
            <Route path="/profile" element={<ProfilePage />} />

            {/* Customer Bookings & Tickets (Protected Customer Flow) */}
            <Route element={<ProtectedRoute />}>
                <Route path="/my-bookings" element={<MyBookingsPage />} />
                <Route path="/my-tickets" element={<MyBookingsPage />} />
                <Route path="/bookings" element={<Navigate to="/my-bookings" replace />} />
                <Route path="/tickets" element={<Navigate to="/my-tickets" replace />} />
                <Route path="/bookings/:bookingId" element={<BookingDetailsPage />} />
                <Route path="/bookings/:bookingId/ticket" element={<TicketPage />} />
                <Route path="/my-tickets/:ticketId" element={<TicketPage />} />
            </Route>

            {/* Customer Event Details → Seat Selection */}
            <Route path="/events/:eventId" element={<CustomerEventDetailsPage />} />
            <Route path="/events/:eventId/seats" element={<SeatSelectionPage />} />
            <Route path="/events/:eventId/select-seats" element={<SeatSelectionPage />} />

            {/* Authenticated Customer Checkout & Payment */}
            <Route element={<ProtectedRoute />}>
                <Route path="/events/:eventId/checkout" element={<CheckoutPage />} />
                <Route path="/events/:eventId/payment" element={<CheckoutPage />} />
            </Route>
            <Route path="/checkout" element={<Navigate to="/events" replace />} />

            {/* Become an Organizer Workflow */}
            <Route path="/become-organizer" element={<BecomeOrganizerPage />} />
            <Route path="/become-organizer/status" element={<OrganizerStatusPage />} />

            {/* Protected Admin Console */}
            <Route element={<ProtectedRoute allowedRoles={["ADMIN"]} />}>
                <Route path="/admin" element={<AdminLayout />}>
                    <Route index element={<Navigate to="/admin/dashboard" replace />} />
                    <Route path="dashboard" element={<AdminDashboardPage />} />
                    <Route path="applications" element={<AdminApplicationsPage />} />
                    <Route path="organizers" element={<AdminOrganizersPage />} />
                    <Route path="users" element={<AdminUsersPage />} />
                    <Route path="events" element={<AdminEventsPage />} />
                    <Route path="bookings" element={<AdminBookingsPage />} />
                    <Route path="attendees" element={<AdminAttendeesPage />} />
                    <Route path="payments" element={<AdminPaymentsPage />} />
                    <Route path="settlements" element={<AdminSettlementsPage />} />
                    <Route path="ledger" element={<AdminLedgerPage />} />
                    <Route path="finance" element={<AdminLedgerPage />} />
                    <Route path="pricing-tax" element={<AdminPricingTaxPage />} />
                    <Route path="system-monitoring" element={<AdminSystemMonitoringPage />} />
                    <Route path="categories" element={<AdminCategoriesPage />} />
                    <Route path="reports" element={<AdminReportsPage />} />
                    <Route path="profile" element={<AdminProfilePage />} />
                </Route>
            </Route>

            {/* Protected Organizer Portal */}
            <Route element={<ProtectedRoute allowedRoles={["ORGANIZER"]} />}>
                <Route path="/organizer" element={<OrganizerLayout />}>
                    <Route index element={<Navigate to="/organizer/dashboard" replace />} />
                    <Route path="dashboard" element={<OrganizerDashboardPage />} />

                    {/* Multi-Step Event Creation Flow */}
                    <Route path="events/create" element={<Navigate to="/organizer/events/create/step-1" replace />} />
                    <Route path="events/create/step-1" element={<CreateEventStep1BasicInfoPage />} />
                    <Route path="events/create/step-2" element={<CreateEventStep2DetailsPage />} />
                    <Route path="events/create/step-3" element={<CreateEventStep3TicketSelectionPage />} />
                    <Route path="events/create/ticket-types" element={<CreateEventTicketTypesPage />} />
                    <Route path="events/create/seat-configuration" element={<CreateEventSeatConfigurationPage />} />
                    <Route path="events/create/review" element={<CreateEventReviewPublishPage />} />

                    {/* Organizer Events Management */}
                    <Route path="events" element={<MyEventsPage />} />
                    <Route path="events/:eventId" element={<EventDetailsPage />} />
                    <Route path="events/:eventId/edit" element={<EditEventPage />} />
                    <Route path="events/:eventId/scan" element={<ScanTicketsPage />} />
                    <Route path="scan" element={<ScanTicketsPage />} />
                    <Route path="bookings" element={<OrganizerBookingsPage />} />
                    <Route path="attendees" element={<OrganizerAttendeesPage />} />
                    <Route path="payments" element={<OrganizerPaymentsPage />} />
                    <Route path="settlements" element={<OrganizerSettlementsPage />} />
                    <Route path="reports" element={<OrganizerReportsPage />} />
                    <Route path="settings" element={<OrganizerPlaceholderPage title="Settings" />} />
                    <Route path="profile" element={<OrganizerProfilePage />} />
                </Route>

                {/* Redirect alias: /organizer/create-event -> /organizer/events/create/step-1 */}
                <Route path="/organizer/create-event" element={<Navigate to="/organizer/events/create/step-1" replace />} />
            </Route>
        </Routes>
    );
}