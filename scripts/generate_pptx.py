from pptx import Presentation
from pptx.util import Inches, Pt, Emu
from pptx.dml.color import RGBColor
from pptx.enum.text import PP_ALIGN, MSO_ANCHOR
from pptx.enum.shapes import MSO_SHAPE
from pptx.oxml.ns import qn

# ---------------------------------------------------------------------------
# Colour palette (from the specification)
# ---------------------------------------------------------------------------
NAVY      = RGBColor(0x0A, 0x26, 0x45)
GOLD      = RGBColor(0xE8, 0xA3, 0x17)
LIGHT     = RGBColor(0xED, 0xF2, 0xF9)
GREEN     = RGBColor(0x2E, 0x8B, 0x57)
RED       = RGBColor(0xC8, 0x55, 0x3D)
PURPLE    = RGBColor(0x6B, 0x5B, 0x95)
AMBER     = RGBColor(0xC4, 0x8A, 0x00)
BLUE      = RGBColor(0x2A, 0x6F, 0x97)
TEXT_DARK = RGBColor(0x1B, 0x2A, 0x41)
WHITE     = RGBColor(0xFF, 0xFF, 0xFF)
GREY      = RGBColor(0x80, 0x80, 0x80)
LIGHT_BLUE= RGBColor(0xA8, 0xC7, 0xDE)

SLIDE_W = Inches(13.333)
SLIDE_H = Inches(7.5)

# ---------------------------------------------------------------------------
# Helper functions
# ---------------------------------------------------------------------------
def add_rect(slide, x, y, w, h, fill, line_color=None, line_w=None, shadow=False):
    shp = slide.shapes.add_shape(MSO_SHAPE.RECTANGLE, x, y, w, h)
    shp.fill.solid()
    shp.fill.fore_color.rgb = fill
    if line_color is None:
        shp.line.fill.background()
    else:
        shp.line.color.rgb = line_color
        shp.line.width = line_w or Pt(1)
    shp.shadow.inherit = False
    return shp

def add_text(slide, x, y, w, h, text, font_name="Calibri", font_size=12,
             color=TEXT_DARK, bold=False, italic=False, align=PP_ALIGN.LEFT,
             anchor=MSO_ANCHOR.TOP, line_spacing=1.0, space_after=4):
    tb = slide.shapes.add_textbox(x, y, w, h)
    tf = tb.text_frame
    tf.word_wrap = True
    tf.vertical_anchor = anchor
    lines = text.split("\n") if isinstance(text, str) else text
    for i, line in enumerate(lines):
        p = tf.paragraphs[0] if i == 0 else tf.add_paragraph()
        p.alignment = align
        p.line_spacing = line_spacing
        p.space_after = Pt(space_after)
        run = p.add_run()
        run.text = line
        f = run.font
        f.name = font_name
        f.size = Pt(font_size)
        f.bold = bold
        f.italic = italic
        f.color.rgb = color
    return tb

def add_header(slide, section_label, title_text, slide_num=None, total=20):
    # navy header band
    add_rect(slide, 0, 0, SLIDE_W, Inches(0.95), NAVY)
    # section label above title
    add_text(slide, Inches(0.5), Inches(0.08), Inches(6), Inches(0.3),
             section_label.upper(), font_name="Cambria", font_size=13,
             color=GOLD, bold=True)
    # white title text on left
    add_text(slide, Inches(0.5), Inches(0.35), Inches(10.5), Inches(0.55),
             title_text, font_name="Cambria", font_size=28,
             color=WHITE, bold=True, anchor=MSO_ANCHOR.MIDDLE)
    # logo placeholder on right
    add_rect(slide, SLIDE_W - Inches(1.1), Inches(0.15), Inches(0.75), Inches(0.65),
             GOLD)
    # thin divider line under band
    add_rect(slide, 0, Inches(0.95), SLIDE_W, Pt(3), GOLD)

def add_visual_strip(slide, y, height, visual_type, items):
    y = Inches(y)
    h = Inches(height)
    x = Inches(0.25)
    w = SLIDE_W - Inches(0.5)
    item_w = (w - Inches(0.2 * (len(items) - 1))) / len(items)
    for i, item in enumerate(items):
        bx = x + Inches(i * (item_w + 0.2))
        add_rect(slide, bx, y, item_w, h, LIGHT, line_color=NAVY, line_w=Pt(1))
        # highlighted gold border if marked
        if item.get("highlight", False):
            add_rect(slide, bx, y, item_w, h, LIGHT, line_color=GOLD, line_w=Pt(2.5))
        txt = item["text"]
        add_text(slide, bx + Inches(0.1), y + Inches(0.1), item_w - Inches(0.2), h - Inches(0.2),
                 txt, font_name="Calibri", font_size=11,
                 color=TEXT_DARK, bold=True, align=PP_ALIGN.CENTER,
                 anchor=MSO_ANCHOR.MIDDLE, line_spacing=0.9)

def add_cards(slide, y, height, cards):
    y = Inches(y)
    h = Inches(height)
    x = Inches(0.25)
    w = (SLIDE_W - Inches(0.5) - Inches(0.4)) / 2
    for i, card in enumerate(cards):
        bx = x + Inches(i * (w + Inches(0.4)))
        add_rect(slide, bx, y, w, h, LIGHT)
        add_rect(slide, bx, y, w, Pt(3), GOLD)
        # bold navy heading
        add_text(slide, bx + Inches(0.15), y + Inches(0.12), w - Inches(0.3), Inches(0.3),
                 card["heading"], font_name="Calibri", font_size=13,
                 color=NAVY, bold=True)
        # body text
        add_text(slide, bx + Inches(0.15), y + Inches(0.5), w - Inches(0.3), h - Inches(0.6),
                 card["body"], font_name="Calibri", font_size=11.5,
                 color=TEXT_DARK, line_spacing=1.05, space_after=2)

def add_footer(slide, slide_num):
    add_text(slide, Inches(0.5), SLIDE_H - Inches(0.45), Inches(6), Inches(0.3),
             "Agent Astra | Project Review 2 | PACE",
             font_name="Calibri", font_size=10, color=GREY)
    add_text(slide, SLIDE_W - Inches(1.5), SLIDE_H - Inches(0.45), Inches(1), Inches(0.3),
             str(slide_num), font_name="Calibri", font_size=10, color=GREY,
             align=PP_ALIGN.RIGHT)

def add_placeholder(slide, x, y, w, h, text):
    tb = slide.shapes.add_textbox(x, y, w, h)
    tf = tb.text_frame
    tf.word_wrap = True
    p = tf.paragraphs[0]
    p.alignment = PP_ALIGN.CENTER
    run = p.add_run()
    run.text = text
    f = run.font
    f.name = "Cambria"
    f.size = Pt(14)
    f.bold = False
    f.italic = True
    f.color.rgb = RED

# ---------------------------------------------------------------------------
# Presentation
# ---------------------------------------------------------------------------
prs = Presentation()
prs.slide_width = SLIDE_W
prs.slide_height = SLIDE_H
blank = prs.slide_layouts[6]

# ---------------------------------------------------------------------------
# SLIDE 1 - Title
# ---------------------------------------------------------------------------
s = prs.slides.add_slide(blank)
add_rect(s, 0, 0, SLIDE_W, SLIDE_H, NAVY)
add_rect(s, 0, SLIDE_H - Inches(1.2), SLIDE_W, Inches(1.2), RGBColor(0x0F, 0x3A, 0x5E))
# logo top left
add_rect(s, Inches(0.5), Inches(0.4), Inches(0.8), Inches(0.6), GOLD)
# Title
add_text(s, Inches(0.5), Inches(1.6), SLIDE_W - Inches(1), Inches(1.2),
         "Agent Astra", font_name="Cambria", font_size=44,
         color=WHITE, bold=True)
# Gold subtitle
add_text(s, Inches(0.5), Inches(2.6), SLIDE_W - Inches(1), Inches(0.6),
         "Project Review 2: Week 2 implementation and live demonstration",
         font_name="Calibri", font_size=20, color=GOLD, bold=True)
# Italic light-blue line
add_text(s, Inches(0.5), Inches(3.3), SLIDE_W - Inches(1), Inches(0.5),
         "Smart Access Control for Enterprise AI Agents",
         font_name="Cambria", font_size=18, color=LIGHT_BLUE, italic=True)
# Team list
add_text(s, Inches(0.5), Inches(4.2), SLIDE_W - Inches(1), Inches(1.6),
         "23KQ1A6199 - PONNURU VENKATA NAGA SAI NIKITHA\n"
         "23KQ1A61B0 - KURRA VENKATA SAI BABA\n"
         "23KQ1A61B9 - PATHAN MAHAMAD KHALEEL\n"
         "23KQ1A6172 - JANGA PRASANNA\n"
         "23KQ1A61A2 - D SURYA PRAKASH RAO",
         font_name="Calibri", font_size=14, color=WHITE)
# Bottom left
add_text(s, Inches(0.5), SLIDE_H - Inches(1.0), Inches(7), Inches(0.4),
         "Group No.: 13-B | Batch: 2023-2027 / Dept. of AI & ML, Pace Institute of Technology and Sciences",
         font_name="Calibri", font_size=11, color=WHITE)
# Bottom right bold
add_text(s, SLIDE_W - Inches(5.5), SLIDE_H - Inches(1.0), Inches(5), Inches(0.4),
         "Guide: G. Shreedevi / Review Date: 22-12-2026",
         font_name="Calibri", font_size=11, color=WHITE, bold=True, align=PP_ALIGN.RIGHT)

# ---------------------------------------------------------------------------
# SLIDE 2 - Table of Contents
# ---------------------------------------------------------------------------
s = prs.slides.add_slide(blank)
add_rect(s, 0, 0, SLIDE_W, SLIDE_H, LIGHT)
add_text(s, Inches(0.5), Inches(0.4), SLIDE_W - Inches(1), Inches(0.5),
         "Table of Contents", font_name="Cambria", font_size=32,
         color=NAVY, bold=True)
add_footer(s, 2)

items = [
    ("03", "Week 2 implementation status"),
    ("04", "Development environment"),
    ("05", "Code modules and integration"),
    ("06", "Data sources"),
    ("07", "Database implementation"),
    ("08", "Frontend implementation"),
    ("09", "Backend services"),
    ("10", "Service connections"),
    ("11", "Agent role and instructions"),
    ("12", "Task planning and tool calls"),
    ("13", "Feature implementation"),
    ("14", "Demonstration input and output"),
    ("15", "Live prototype demonstration"),
    ("16", "Execution log"),
    ("17", "Functional test cases"),
    ("18", "Preliminary performance"),
    ("19", "Team contributions"),
    ("20", "Week 2 findings and limitations"),
]

col_w = (SLIDE_W - Inches(1.2)) / 2
for i, (num, text) in enumerate(items):
    col = i // 9
    row = i % 9
    bx = Inches(0.5 + col * (col_w + 0.2))
    by = Inches(1.2 + row * 0.62)
    # number square
    add_rect(s, bx, by, Inches(0.4), Inches(0.4), NAVY)
    add_text(s, bx, by, Inches(0.4), Inches(0.4), num,
             font_name="Cambria", font_size=14, color=WHITE, bold=True,
             align=PP_ALIGN.CENTER, anchor=MSO_ANCHOR.MIDDLE)
    add_text(s, bx + Inches(0.5), by, col_w - Inches(0.6), Inches(0.5),
             text, font_name="Calibri", font_size=13, color=TEXT_DARK,
             anchor=MSO_ANCHOR.MIDDLE)

# ---------------------------------------------------------------------------
# SLIDES 3-20
# ---------------------------------------------------------------------------
slides_data = [
    {
        "section": "IMPLEMENTATION",
        "title": "Week 2 implementation status",
        "visual": {"type": "STATS", "y": 1.35, "h": 1.1,
                   "items": [
                       {"text": "4 / verdicts", "highlight": False},
                       {"text": "8 / web UI pages", "highlight": False},
                       {"text": "9 / modules unit-tested", "highlight": False},
                       {"text": "Go + React / stack", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Working features",
             "body": "Build: Agent Astra backend (Go) and React web UI on the Pipelock base. Working: employee, department, role and resource management; authorization engine with four verdicts (ALLOW, DENY, REDACT, ELEVATE); audit log; REST API with bearer-token login; 8-page web UI."},
            {"heading": "Demonstration evidence",
             "body": "Verified by unit tests: a suspended employee reading a public resource gets DENY, and a cross-department read of confidential data gets REDACT.\n[add one live API input and output from the demo.]\nSimulated: all data is synthetic, and the Pipelock tool-call hook is not yet connected."},
        ]
    },
    {
        "section": "IMPLEMENTATION",
        "title": "Development environment",
        "visual": {"type": "BADGES", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Go 1.27.5", "highlight": False},
                       {"text": "React 18.2", "highlight": False},
                       {"text": "TypeScript 5.3", "highlight": False},
                       {"text": "Vite 5", "highlight": False},
                       {"text": "SQLite", "highlight": False},
                       {"text": "Pipelock", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Runtime configuration",
             "body": "Go 1.27.5 on Windows; React 18.2, TypeScript 5.3, Vite 5; SQLite (modernc.org/sqlite v1.60.1); built on the open-source Pipelock firewall. Repository commit: [add commit ID after the GitHub push]"},
            {"heading": "Startup check",
             "body": "Backend: pipelock.exe run --config ./pipelock.yaml --listen 127.0.0.1:8888. Frontend: npm run build, then npx serve -s dist -l 3000. Config check output: Passed: 78, Failed: 0."},
        ]
    },
    {
        "section": "IMPLEMENTATION",
        "title": "Code modules and integration",
        "visual": {"type": "FLOW", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Identity", "highlight": False},
                       {"text": "RBAC", "highlight": False},
                       {"text": "Resource", "highlight": False},
                       {"text": "Authz engine", "highlight": True},
                       {"text": "Audit log", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Implemented modules",
             "body": "Code folder internal/orgguard/ (older project name): identity, department, rbac with engine, resource, authz, approval, audit and api. Frontend in frontend/src/. Entry points: api/server.go (REST) and authz/engine.go, Authorize()."},
            {"heading": "Integration evidence",
             "body": "Authorize() reads the employee (identity), checks permission (rbac), reads the resource (resource) and returns a Decision with verdict and reason, which audit.Log() stores. MCP hook: internal/mcp/input.go (not yet connected to the run command)."},
        ]
    },
    {
        "section": "IMPLEMENTATION",
        "title": "Data sources",
        "visual": {"type": "BADGES", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "PUBLIC", "highlight": False},
                       {"text": "INTERNAL", "highlight": False},
                       {"text": "CONFIDENTIAL", "highlight": False},
                       {"text": "RESTRICTED", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Source inventory",
             "body": "All data is synthetic and created by the team: employees, departments, roles and resources for HR, Finance and IT, stored in SQLite. No real company data or external datasets, so no access terms apply. Created on: [add date]"},
            {"heading": "Coverage",
             "body": "Covers requests about employee records, finance records and IT systems across four sensitivity levels: Public, Internal, Confidential, Restricted. Missing: large test sets, and request logs from a live agent."},
        ]
    },
    {
        "section": "IMPLEMENTATION",
        "title": "Database implementation",
        "visual": {"type": "BADGES", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "employees", "highlight": False},
                       {"text": "departments", "highlight": False},
                       {"text": "roles", "highlight": False},
                       {"text": "resources", "highlight": False},
                       {"text": "approvals", "highlight": False},
                       {"text": "audit", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Stored records",
             "body": "SQLite, one database file per module (employees, departments, roles, resources, approvals, audit). Sample audit record: employee emp-1, resource res-public, operation READ, decision ALLOW, source authz_engine. Link fields: employee_id, resource_id, operation."},
            {"heading": "Persistence check",
             "body": "Unit tests close and reopen each store and read back the same records: passed for identity, department, resource, roles, audit and approvals. [add live restart check with screenshot.]"},
        ]
    },
    {
        "section": "IMPLEMENTATION",
        "title": "Frontend implementation",
        "visual": {"type": "WIREFRAME", "y": 1.35, "h": 1.8},
        "cards": [
            {"heading": "Primary screen",
             "body": "[Insert screenshot of the Authorize page.] The user enters employee ID, resource ID and operation (READ, WRITE, EXPORT or DELETE) and clicks the check button; the verdict and reason appear. Login uses a bearer token."},
            {"heading": "Navigation",
             "body": "The top menu links Dashboard, Employees, Departments, Roles, Resources, Approvals, Authorize and Audit. Errors show as a red message; the user corrects the form and submits again. The Approvals page is a placeholder for now."},
        ]
    },
    {
        "section": "IMPLEMENTATION",
        "title": "Backend services",
        "visual": {"type": "FLOW", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Token", "highlight": False},
                       {"text": "Validate", "highlight": False},
                       {"text": "Employee", "highlight": False},
                       {"text": "Permission", "highlight": False},
                       {"text": "Resource", "highlight": False},
                       {"text": "Verdict", "highlight": True},
                   ]},
        "cards": [
            {"heading": "Request handling",
             "body": "The Go REST API (api/server.go) checks the bearer token, validates the fields and the operation, then calls the authorization engine. The employee must exist and be active, hold a role with the permission, and the resource must exist."},
            {"heading": "Business rules",
             "body": "Rule in code: restricted data always needs approval, and confidential data read across departments is redacted. A request breaking a rule returns REDACT or REQUIRE_APPROVAL with a reason. An invalid operation returns HTTP 400; if a service is missing the engine denies (fail closed)."},
        ]
    },
    {
        "section": "IMPLEMENTATION",
        "title": "Service connections",
        "visual": {"type": "FLOW", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Browser UI :3000", "highlight": False},
                       {"text": "API :8888", "highlight": True},
                       {"text": "SQLite files", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Running services",
             "body": "Browser UI (port 3000) calls the Pipelock and Agent Astra API (127.0.0.1:8888), which reads SQLite files. Example: POST /api/v1/orgguard/authorize with a bearer token returns 200 and a verdict. [add the real request and status from the demo.]"},
            {"heading": "Connection failure",
             "body": "Not tested live yet. Expected: with the backend stopped, the UI shows a network error message. [Stop the service, then add a screenshot of the message.]"},
        ]
    },
    {
        "section": "IMPLEMENTATION",
        "title": "Agent role and instructions",
        "visual": {"type": "BADGES", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Agent picks tools", "highlight": False},
                       {"text": "Rules decide access", "highlight": False},
                       {"text": "Approval for risky actions", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Agent responsibilities",
             "body": "Status: no AI agent is built yet. Planned: the agent only chooses tools; it never decides access. Permissions come from the fixed authorization rules, and export, delete and restricted data need approval."},
            {"heading": "Prompt design",
             "body": "No system prompt exists yet. Planned rule: use a tool only for the signed-in employee, and if the employee, resource or operation is missing, ask the user instead of guessing. [Replace with the final prompt.]"},
        ]
    },
    {
        "section": "IMPLEMENTATION",
        "title": "Task planning and tool calls",
        "visual": {"type": "FLOW", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Request", "highlight": False},
                       {"text": "Plan step", "highlight": False},
                       {"text": "Authorize", "highlight": True},
                       {"text": "Tool call", "highlight": False},
                       {"text": "Result", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Execution policy",
             "body": "Planned: the agent chooses the next step from the user request and the last tool result, and each tool call goes to the authorization engine first. A DENY stops the plan and is reported to the user. Status: agent loop not built yet."},
            {"heading": "Tool contract",
             "body": "Authorize tool: arguments employee_id, resource_id, operation, optional department_id. Returns verdict, reason and evaluated_at. Timeout and retry limit: [not set yet]"},
        ]
    },
    {
        "section": "IMPLEMENTATION",
        "title": "Feature implementation",
        "visual": {"type": "FLOW", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Attributes", "highlight": False},
                       {"text": "Authorize()", "highlight": True},
                       {"text": "ALLOW / DENY", "highlight": False},
                       {"text": "REDACT / ELEVATE", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Working behaviour",
             "body": "Feature: department-aware, attribute-based authorization on top of Pipelock. It runs in authz/engine.go, Authorize(): employee status, role permission, resource owner department and sensitivity decide the verdict."},
            {"heading": "Effect on the result",
             "body": "Without the feature there is no department check in the flow. With it, a cross-department confidential read returns REDACT and restricted data needs approval. [add a side-by-side demo run.]"},
        ]
    },
    {
        "section": "LIVE DEMONSTRATION",
        "title": "Demonstration input and output",
        "visual": {"type": "FLOW", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "POST /authorize", "highlight": False},
                       {"text": "Engine checks", "highlight": False},
                       {"text": "REDACT", "highlight": True},
                       {"text": "Audit entry", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Live request",
             "body": "POST /api/v1/orgguard/authorize with a bearer token. Body: employee_id emp-hr-1, resource_id res-finance-confidential, operation READ, department_id dept-finance. Starting data: HR admin role with read and write; resource owned by Finance, CONFIDENTIAL."},
            {"heading": "Verified response",
             "body": "Expected verdict: REDACT (cross-department confidential read). Check: the audit entry on the Audit page and the matching unit test. [Replace with the real response after the live run.]"},
        ]
    },
    {
        "section": "LIVE DEMONSTRATION",
        "title": "Live prototype demonstration",
        "visual": {"type": "FLOW", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Authorize page", "highlight": True},
                       {"text": "API", "highlight": False},
                       {"text": "Database", "highlight": False},
                       {"text": "Audit page", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Starting the task",
             "body": "Open the Authorize page, enter employee, resource and operation, and click check. The AI agent and its tool selection are not built yet, so the demo calls the authorization step directly."},
            {"heading": "Checking the result",
             "body": "Compare the verdict with the Audit page entry and the saved record. Simulated: the AI agent and the MCP server. The API, database and web UI run locally."},
        ]
    },
    {
        "section": "LIVE DEMONSTRATION",
        "title": "Execution log",
        "visual": {"type": "BADGES", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "id", "highlight": False},
                       {"text": "employee_id", "highlight": False},
                       {"text": "resource_id", "highlight": False},
                       {"text": "operation", "highlight": False},
                       {"text": "decision", "highlight": False},
                       {"text": "reason", "highlight": False},
                       {"text": "timestamp", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Run details",
             "body": "Run ID, elapsed time and tool called: [capture during the demo]. Each audit entry already stores id, employee_id, resource_id, operation, decision, reason, timestamp and source."},
            {"heading": "Tool response",
             "body": "Compare the verdict in the API response with the one shown in the UI and the Audit page. [add after the live run.]"},
        ]
    },
    {
        "section": "RESULTS",
        "title": "Functional test cases",
        "visual": {"type": "BADGES", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Valid -> ALLOW PASS", "highlight": False},
                       {"text": "Empty ID -> DENY PASS", "highlight": False},
                       {"text": "Bad operation -> 400 PASS", "highlight": False},
                       {"text": "Wrong token -> 401 PASS", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Normal operation",
             "body": "Valid request: an active employee with permission reads a public resource. Expected ALLOW, actual ALLOW (pass). Create, read and update of an employee through the API: pass."},
            {"heading": "Failure handling",
             "body": "Empty employee ID, unknown employee or unknown resource: DENY (pass). Invalid operation: HTTP 400 (pass). Wrong token: 401 (pass). Backend stopped: [not tested yet]"},
        ]
    },
    {
        "section": "RESULTS",
        "title": "Preliminary performance",
        "visual": {"type": "STATS", "y": 1.35, "h": 1.1,
                   "items": [
                       {"text": "All pass / unit tests", "highlight": False},
                       {"text": "[ ? ] % / success rate (add)", "highlight": False},
                       {"text": "[ ? ] s / median time (measure)", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Measurement method",
             "body": "Success means the engine returns the expected verdict. Sample: Go unit tests in 9 packages on synthetic data, one run each. Model version: not applicable, because no LLM is used yet."},
            {"heading": "Results and limits",
             "body": "All unit tests passed. Success rate = passed / attempted x 100: [add final count]. Median decision time: not measured yet; test times include database setup, so they are not decision latency."},
        ]
    },
    {
        "section": "RESULTS",
        "title": "Team contributions",
        "visual": {"type": "BADGES", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Identity", "highlight": False},
                       {"text": "Roles", "highlight": False},
                       {"text": "Resources", "highlight": False},
                       {"text": "Authz", "highlight": False},
                       {"text": "Audit", "highlight": False},
                       {"text": "API + UI", "highlight": False},
                       {"text": "Approval API", "highlight": False},
                       {"text": "Pipelock hook", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Individual work",
             "body": "[Name]: research and documentation. [Name]: Pipelock setup and integration. [Name]: employee and department data. [Name]: access-control engine. [Name]: dashboard and testing. [add a commit or test log link for each.]"},
            {"heading": "Progress estimate",
             "body": "Completed: identity, department, roles, resources, authorization, audit, REST API, web UI. In progress: approval endpoints, Pipelock hook connection. Estimate: [add % and basis]"},
        ]
    },
    {
        "section": "RESULTS",
        "title": "Week 2 findings and limitations",
        "visual": {"type": "BADGES", "y": 1.35, "h": 1.0,
                   "items": [
                       {"text": "Verdicts OK", "highlight": False},
                       {"text": "Fail-closed OK", "highlight": False},
                       {"text": "Persistence OK", "highlight": False},
                       {"text": "Hook not connected", "highlight": False},
                       {"text": "No agent yet", "highlight": False},
                       {"text": "OPA, PostgreSQL pending", "highlight": False},
                   ]},
        "cards": [
            {"heading": "Verified results",
             "body": "Unit tests verify all four verdicts, fail-closed behaviour, blocked self-approval, data kept after restart and API authentication. Live demo results: [add from the demo run]"},
            {"heading": "Open issues",
             "body": "Open: Pipelock hook not connected; approval HTTP endpoints missing; no agent or end-to-end run; OPA/Rego and PostgreSQL not started (SQLite used); latency not measured. Workaround: demo through the Authorize page."},
        ]
    },
]

for idx, sd in enumerate(slides_data):
    slide_num = idx + 3
    s = prs.slides.add_slide(blank)
    # navy header band
    add_rect(s, 0, 0, SLIDE_W, Inches(0.95), NAVY)
    # section label above title
    add_text(s, Inches(0.5), Inches(0.08), Inches(6), Inches(0.3),
             sd["section"].upper(), font_name="Cambria", font_size=13,
             color=GOLD, bold=True)
    # white title text on left
    add_text(s, Inches(0.5), Inches(0.35), Inches(10.5), Inches(0.55),
             sd["title"], font_name="Cambria", font_size=28,
             color=WHITE, bold=True, anchor=MSO_ANCHOR.MIDDLE)
    # logo placeholder on right
    add_rect(s, SLIDE_W - Inches(1.1), Inches(0.15), Inches(0.75), Inches(0.65),
             GOLD)
    # thin divider line under band
    add_rect(s, 0, Inches(0.95), SLIDE_W, Pt(3), GOLD)

    # visual strip
    vt = sd["visual"]
    if vt["type"] == "STATS":
        add_rect(s, Inches(0.25), Inches(1.25), SLIDE_W - Inches(0.5), Inches(vt["h"]), LIGHT)
        add_rect(s, Inches(0.25), Inches(1.25), SLIDE_W - Inches(0.5), Pt(3), GOLD)
        items = vt["items"]
        item_w = (SLIDE_W - Inches(0.7)) / len(items)
        for i, it in enumerate(items):
            bx = Inches(0.25 + i * (item_w + 0.15))
            add_rect(s, bx, Inches(1.28), item_w - Inches(0.1), Inches(vt["h"]) - Inches(0.06),
                     LIGHT, line_color=NAVY, line_w=Pt(1))
            add_text(s, bx + Inches(0.05), Inches(1.32), item_w - Inches(0.2), Inches(vt["h"]) - Inches(0.14),
                     it["text"], font_name="Cambria", font_size=14,
                     color=NAVY, bold=True, align=PP_ALIGN.CENTER)
    elif vt["type"] == "BADGES":
        items = vt["items"]
        item_w = (SLIDE_W - Inches(0.7)) / len(items)
        for i, it in enumerate(items):
            bx = Inches(0.25 + i * (item_w + 0.15))
            add_rect(s, bx, Inches(1.28), item_w - Inches(0.1), Inches(vt["h"]) - Inches(0.06),
                     NAVY, line_color=GOLD, line_w=Pt(1))
            add_text(s, bx + Inches(0.03), Inches(1.32), item_w - Inches(0.16), Inches(vt["h"]) - Inches(0.14),
                     it["text"], font_name="Calibri", font_size=11,
                     color=WHITE, bold=True, align=PP_ALIGN.CENTER,
                     line_spacing=0.9)
    elif vt["type"] == "FLOW":
        items = vt["items"]
        item_w = (SLIDE_W - Inches(0.9)) / len(items)
        for i, it in enumerate(items):
            bx = Inches(0.25 + i * (item_w + 0.15))
            col = GOLD if it.get("highlight") else NAVY
            add_rect(s, bx, Inches(1.28), item_w - Inches(0.1), Inches(vt["h"]) - Inches(0.06),
                     LIGHT, line_color=col, line_w=Pt(2 if it.get("highlight") else 1.5))
            add_text(s, bx + Inches(0.03), Inches(1.32), item_w - Inches(0.16), Inches(vt["h"]) - Inches(0.14),
                     it["text"], font_name="Calibri", font_size=10.5,
                     color=TEXT_DARK, bold=True, align=PP_ALIGN.CENTER,
                     line_spacing=0.85)
            if i < len(items) - 1:
                ax = bx + item_w - Inches(0.1)
                add_rect(s, Inches(ax), Inches(1.55), Inches(0.12), Inches(0.08), GOLD)
    elif vt["type"] == "WIREFRAME":
        add_rect(s, Inches(0.25), Inches(1.28), SLIDE_W - Inches(0.5), Inches(vt["h"]), LIGHT)
        add_rect(s, Inches(0.25), Inches(1.28), SLIDE_W - Inches(0.5), Pt(3), GOLD)
        add_text(s, Inches(0.35), Inches(1.32), Inches(1.2), Inches(0.3),
                 "Browser UI", font_name="Cambria", font_size=11,
                 color=NAVY, bold=True)
        add_text(s, Inches(1.5), Inches(1.32), SLIDE_W - Inches(2), Inches(0.3),
                 "━━━━━ Menu bar: Dashboard, Employees, Departments, Roles, Resources, Approvals, Authorize [gold = active], Audit ━━━━━",
                 font_name="Calibri", font_size=10, color=TEXT_DARK)
        add_rect(s, Inches(1.5), Inches(1.72), SLIDE_W - Inches(2.2), Inches(1.3), NAVY)
        add_text(s, Inches(1.7), Inches(1.9), SLIDE_W - Inches(2.6), Inches(1.0),
                 "[Insert screenshot of the Authorize page here]",
                 font_name="Cambria", font_size=14, color=RED, italic=True,
                 align=PP_ALIGN.CENTER, anchor=MSO_ANCHOR.MIDDLE)

    # two cards side by side
    add_cards(s, Inches(2.75), Inches(3.6), sd["cards"])

    # footer
    add_footer(s, slide_num)

# ---------------------------------------------------------------------------
# Save
# ---------------------------------------------------------------------------
out = r"C:\Users\saiku\Downloads\pipelock-main\OrgGuard_Project_Review_2.pptx"
prs.save(out)
print(f"Saved {out} with {len(prs.slides.__iter__.__self__._sldIdLst)} slides")
