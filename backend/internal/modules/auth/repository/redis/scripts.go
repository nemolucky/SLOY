package redis

import _ "embed"

//go:embed scripts/otp_budget.lua
var otpBudgetScript string

//go:embed scripts/create_otp.lua
var createOTPScript string

//go:embed scripts/create_session.lua
var createSessionLua string

//go:embed scripts/reserve_otp.lua
var reserveOTPScript string

//go:embed scripts/revoke_all_sessions.lua
var revokeAllSessionsLua string

//go:embed scripts/revoke_authenticated_session.lua
var revokeAuthenticatedSessionLua string

//go:embed scripts/revoke_session.lua
var revokeSessionLua string

//go:embed scripts/rotate_session.lua
var rotateSessionLua string

//go:embed scripts/session_index.lua
var sessionIndexLua string

//go:embed scripts/verify_otp.lua
var verifyOTPScript string
