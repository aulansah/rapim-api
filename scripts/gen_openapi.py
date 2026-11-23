#!/usr/bin/env python3
"""Generates internal/server/openapi.json (OpenAPI 3.0) from the compact
endpoint table below. Run after changing an endpoint:

    python3 scripts/gen_openapi.py

internal/server/openapi_test.go fails if a Fiber route is missing here (or the
other way round), so the spec cannot silently drift from the code.
"""
import json, pathlib

S = lambda name: {"$ref": f"#/components/schemas/{name}"}
ARR = lambda name: {"type": "array", "items": S(name)}
STR, BOOL, INT, NUM = {"type": "string"}, {"type": "boolean"}, {"type": "integer"}, {"type": "number"}
UUID = {"type": "string", "format": "uuid"}
TIME = {"type": "string", "format": "date-time"}

def obj(props, required=()):
    o = {"type": "object", "properties": props}
    if required:
        o["required"] = list(required)
    return o

schemas = {
    "Error": obj({"code": STR, "error": STR, "details": {"type": "object", "additionalProperties": STR}}),
    "Health": obj({"status": STR, "time": TIME}),
    "Profile": obj({"id": UUID, "name": STR, "firstName": STR, "email": STR, "role": {"type": "string", "enum": ["attendee", "admin"]},
                    "jobTitle": STR, "company": STR, "avatarUrl": STR}),
    "TokenPair": obj({"accessToken": STR, "refreshToken": STR, "expiresAt": TIME, "user": S("Profile")}),
    "RegisterInput": obj({"name": {**STR, "minLength": 2, "maxLength": 100}, "email": {**STR, "format": "email"},
                          "password": {**STR, "minLength": 8, "maxLength": 72}, "jobTitle": STR, "company": STR},
                         ["name", "email", "password"]),
    "LoginInput": obj({"email": {**STR, "format": "email"}, "password": STR}, ["email", "password"]),
    "RefreshInput": obj({"refreshToken": STR}, ["refreshToken"]),
    "UpdateProfileInput": obj({"name": STR, "jobTitle": STR, "company": STR}),
    "Settings": obj({"pushNotifications": BOOL, "darkMode": BOOL, "rundownReminder": BOOL, "language": STR, "appVersion": STR}, ["language"]),
    "Akhlak": obj({"key": STR, "description": STR}),
    "News": obj({"id": UUID, "tag": STR, "title": STR, "body": STR, "timestamp": TIME}),
    "NewsInput": obj({"tag": STR, "title": {**STR, "minLength": 3}, "body": STR}, ["tag", "title"]),
    "Session": obj({"id": UUID, "time": {**STR, "example": "09.00"}, "title": STR, "location": STR}),
    "Day": obj({"id": UUID, "label": STR, "date": {**STR, "format": "date"}, "sessions": ARR("Session")}),
    "DayInput": obj({"label": STR, "date": {**STR, "format": "date"}}, ["label", "date"]),
    "SessionInput": obj({"time": STR, "title": STR, "location": STR}, ["time", "title"]),
    "GalleryItem": obj({"id": UUID, "day": STR, "imageUrl": STR, "caption": STR}),
    "GalleryInput": obj({"day": STR, "imageUrl": {**STR, "format": "uri"}, "caption": STR}, ["day", "imageUrl"]),
    "Feedback": obj({"id": UUID, "title": STR, "description": STR, "url": STR}),
    "Content": obj({"id": UUID, "name": STR, "meta": STR, "fileUrl": STR, "sizeKb": INT}),
    "QaItem": obj({"id": UUID, "question": STR, "meta": STR, "answer": STR, "upvotes": INT, "answered": BOOL, "upvoted": BOOL}),
    "AskInput": obj({"question": {**STR, "minLength": 5, "maxLength": 500}}, ["question"]),
    "AnswerInput": obj({"answer": STR, "answeredBy": STR}, ["answer", "answeredBy"]),
    "Presence": obj({"userName": STR, "qrValue": STR}),
    "CheckInInput": obj({"qrValue": STR, "lat": NUM, "lng": NUM}, ["qrValue"]),
    "AttendanceRecord": obj({"id": UUID, "title": STR, "subtitle": STR, "status": {"type": "string", "enum": ["pending", "present"]}, "checkedInAt": TIME}),
    "CheckInResponse": obj({"success": BOOL, "code": {"type": "string", "enum": ["ok", "invalid_qr", "location_required", "outside_geofence", "nothing_pending"]},
                            "message": STR, "distanceMeters": NUM, "radiusMeters": INT, "record": S("AttendanceRecord")}),
    "Location": obj({"name": STR, "lat": NUM, "lng": NUM, "radiusMeters": INT}),
    "Distance": obj({"distanceMeters": NUM, "radiusMeters": INT, "inside": BOOL}),
    "Notification": obj({"id": UUID, "title": STR, "subtitle": STR, "unread": BOOL, "sentAt": TIME, "link": STR}),
    "PublishInput": obj({"title": STR, "link": {**STR, "example": "rapim://app/rundown"}}, ["title"]),
    "DeviceInput": obj({"token": STR, "platform": {"type": "string", "enum": ["android", "ios"]}}, ["token", "platform"]),
    "Device": obj({"token": STR, "platform": STR, "registeredAt": TIME}),
}

# method, path, tag, summary, request schema, (status, response schema), auth, admin, extra
E = [
    ("get", "/api/health", "System", "Health check (database ping)", None, (200, "Health"), False, False, {}),
    ("post", "/api/auth/register", "Auth", "Register an attendee", "RegisterInput", (201, "TokenPair"), False, False, {"409": "Email already registered"}),
    ("post", "/api/auth/login", "Auth", "Log in", "LoginInput", (200, "TokenPair"), False, False, {"401": "Invalid email or password"}),
    ("post", "/api/auth/refresh", "Auth", "Rotate refresh token", "RefreshInput", (200, "TokenPair"), False, False, {"401": "Invalid, expired or reused token"}),
    ("post", "/api/auth/logout", "Auth", "Revoke refresh token", "RefreshInput", (204, None), False, False, {}),
    ("get", "/api/profile", "Profile", "Current user profile", None, (200, "Profile"), True, False, {}),
    ("patch", "/api/profile", "Profile", "Partially update profile", "UpdateProfileInput", (200, "Profile"), True, False, {}),
    ("get", "/api/settings", "Profile", "Get settings", None, (200, "Settings"), True, False, {}),
    ("put", "/api/settings", "Profile", "Replace settings", "Settings", (200, "Settings"), True, False, {}),
    ("get", "/api/akhlak", "Content", "AKHLAK core values", None, (200, ["Akhlak"]), True, False, {}),
    ("get", "/api/news", "Content", "List news (newest first, cached)", None, (200, ["News"]), True, False, {}),
    ("get", "/api/news/{id}", "Content", "Get one news item", None, (200, "News"), True, False, {"404": "Not found"}),
    ("post", "/api/news", "Admin", "Create news", "NewsInput", (201, "News"), True, True, {}),
    ("put", "/api/news/{id}", "Admin", "Update news", "NewsInput", (200, "News"), True, True, {"404": "Not found"}),
    ("delete", "/api/news/{id}", "Admin", "Soft-delete news", None, (204, None), True, True, {"404": "Not found"}),
    ("get", "/api/rundown", "Content", "Rundown days with sessions", None, (200, ["Day"]), True, False, {}),
    ("post", "/api/rundown/days", "Admin", "Add a rundown day", "DayInput", (201, "Day"), True, True, {}),
    ("post", "/api/rundown/days/{id}/sessions", "Admin", "Add a session to a day", "SessionInput", (201, "Session"), True, True, {"404": "Day not found"}),
    ("delete", "/api/rundown/sessions/{id}", "Admin", "Soft-delete a session", None, (204, None), True, True, {"404": "Not found"}),
    ("get", "/api/gallery", "Content", "Gallery, optionally filtered by day", None, (200, ["GalleryItem"]), True, False, {}),
    ("post", "/api/gallery", "Admin", "Add a gallery photo (by URL)", "GalleryInput", (201, "GalleryItem"), True, True, {}),
    ("get", "/api/feedback", "Content", "Feedback / survey forms", None, (200, ["Feedback"]), True, False, {}),
    ("get", "/api/content", "Content", "Downloadable materials", None, (200, ["Content"]), True, False, {}),
    ("get", "/api/selfie/frames", "Content", "Selfie frame names", None, (200, {"type": "array", "items": STR}), True, False, {}),
    ("get", "/api/askboe", "Ask the BoE", "List questions (most upvoted first)", None, (200, ["QaItem"]), True, False, {}),
    ("post", "/api/askboe", "Ask the BoE", "Ask a question", "AskInput", (201, "QaItem"), True, False, {}),
    ("post", "/api/askboe/{id}/upvote", "Ask the BoE", "Upvote (idempotent)", None, (200, "QaItem"), True, False, {"404": "Not found"}),
    ("delete", "/api/askboe/{id}/upvote", "Ask the BoE", "Remove upvote (idempotent)", None, (200, "QaItem"), True, False, {"404": "Not found"}),
    ("put", "/api/askboe/{id}/answer", "Admin", "Answer a question", "AnswerInput", (200, "QaItem"), True, True, {"404": "Not found"}),
    ("get", "/api/help", "Content", "Help FAQs", None, (200, ["QaItem"]), True, False, {}),
    ("get", "/api/presence", "Attendance", "QR value for the current user", None, (200, "Presence"), True, False, {}),
    ("post", "/api/presence/checkin", "Attendance", "Check in (QR + geofence). Rejections are 200 with success=false", "CheckInInput", (200, "CheckInResponse"), True, False, {}),
    ("get", "/api/attendance", "Attendance", "Attendance per slot for the current user", None, (200, ["AttendanceRecord"]), True, False, {}),
    ("get", "/api/location", "Attendance", "Venue and geofence radius", None, (200, "Location"), True, False, {}),
    ("get", "/api/location/distance", "Attendance", "Distance from a point to the venue", None, (200, "Distance"), True, False, {"400": "Invalid coordinates"}),
    ("get", "/api/notifications", "Notifications", "Notifications with per-user read state", None, (200, ["Notification"]), True, False, {}),
    ("post", "/api/notifications", "Admin", "Publish a notification (and push)", "PublishInput", (201, "Notification"), True, True, {}),
    ("patch", "/api/notifications/{id}/read", "Notifications", "Mark as read (idempotent)", None, (200, "Notification"), True, False, {"404": "Not found"}),
    ("post", "/api/devices", "Notifications", "Register a push token (upsert)", "DeviceInput", (201, "Device"), True, False, {}),
    ("delete", "/api/devices/{token}", "Notifications", "Unregister a push token you own", None, (204, None), True, False, {"404": "Not found"}),
]

QUERY = {
    "/api/gallery": [("day", False, STR, "e.g. Day 1")],
    "/api/location/distance": [("lat", True, NUM, "Latitude"), ("lng", True, NUM, "Longitude")],
}

def schema_ref(x):
    if x is None:
        return None
    if isinstance(x, list):
        return ARR(x[0])
    if isinstance(x, dict):
        return x
    return S(x)

def err(desc):
    return {"description": desc, "content": {"application/json": {"schema": S("Error")}}}

paths = {}
for method, path, tag, summary, req, (status, res), auth, admin, extra in E:
    op = {"tags": [tag], "summary": summary, "operationId": method + path.replace("/api", "").replace("/", "_").replace("{", "").replace("}", ""), "responses": {}}
    params = []
    for seg in path.split("/"):
        if seg.startswith("{"):
            name = seg[1:-1]
            params.append({"name": name, "in": "path", "required": True, "schema": STR if name == "token" else UUID})
    for name, required, sch, desc in QUERY.get(path, []) if method == "get" else []:
        params.append({"name": name, "in": "query", "required": required, "schema": sch, "description": desc})
    if params:
        op["parameters"] = params
    if req:
        op["requestBody"] = {"required": True, "content": {"application/json": {"schema": S(req)}}}
    r = {"description": "OK"}
    if res is not None:
        r["content"] = {"application/json": {"schema": schema_ref(res)}}
    op["responses"][str(status)] = r
    if req:
        op["responses"]["400"] = err("Malformed JSON")
        op["responses"]["422"] = err("Validation failed (details per field)")
    if auth:
        op["security"] = [{"bearerAuth": []}]
        op["responses"]["401"] = err("Missing or invalid token")
    else:
        op["security"] = []
    if admin:
        op["responses"]["403"] = err("Admin role required")
    for code, desc in extra.items():
        op["responses"][code] = err(desc)
    paths.setdefault(path, {})[method] = op

spec = {
    "openapi": "3.0.3",
    "info": {"title": "RAPIM API", "version": "1.0.0",
             "description": "REST API for the RAPIM TelkomGroup event companion app. Log in with "
                            "auldy@rapim.test or admin@rapim.test (password rapim12345), then press Authorize "
                            "and paste the accessToken."},
    "servers": [{"url": "/"}],
    "tags": [{"name": t} for t in ["System", "Auth", "Profile", "Content", "Ask the BoE", "Attendance", "Notifications", "Admin"]],
    "paths": paths,
    "components": {"schemas": schemas,
                   "securitySchemes": {"bearerAuth": {"type": "http", "scheme": "bearer", "bearerFormat": "JWT"}}},
}
out = pathlib.Path(__file__).resolve().parent.parent / "internal" / "server" / "openapi.json"
out.write_text(json.dumps(spec, indent=2, ensure_ascii=False) + "\n")
print(f"wrote {out} ({len(E)} operations)")
