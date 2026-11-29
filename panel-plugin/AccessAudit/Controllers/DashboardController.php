<?php

namespace Plugin\AccessAudit\Controllers;

use App\Http\Controllers\Controller;
use Illuminate\Http\Response;

class DashboardController extends Controller
{
    public function index(): Response
    {
        return response()
            ->view('access_audit::dashboard')
            ->header('X-Frame-Options', 'DENY')
            ->header('X-Content-Type-Options', 'nosniff')
            ->header('Referrer-Policy', 'same-origin');
    }
}
