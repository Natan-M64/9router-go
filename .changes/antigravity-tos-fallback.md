### Fixed
- Park Antigravity accounts on structured `TOS_VIOLATION` responses during local account fallback, without storing the response or appeal link. Generic 403 responses retain their existing handling.
- Verified with focused fallback tests covering account-wide selection and a generic 403 control.
