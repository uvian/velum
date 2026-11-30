<?php

namespace Plugin\AccessAudit\Controllers;

use App\Http\Controllers\Controller;
use Illuminate\Http\Response;
use Plugin\AccessAudit\Middleware\InjectAdminEntryMiddleware;

class DashboardController extends Controller
{
    public function index(): Response
    {
        $adminPath = InjectAdminEntryMiddleware::resolveAdminPath();
        $adminUrl = $adminPath !== '' ? '/' . $adminPath : '/';

        return response()
            ->view('AccessAudit::dashboard', ['adminUrl' => $adminUrl])
            ->header('X-Frame-Options', 'DENY')
            ->header('X-Content-Type-Options', 'nosniff')
            ->header('Referrer-Policy', 'same-origin');
    }
}
