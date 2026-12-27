import sqlite3
import json

conn = sqlite3.connect("C:/Users/saiku/Downloads/pipelock-main/data/orgguard.db")
cursor = conn.cursor()

# Check if table exists
cursor.execute("SELECT name FROM sqlite_master WHERE type='table' AND name='org_audit_entries'")
result = cursor.fetchone()
print(f"Table exists: {result is not None}")

if result:
    # Check count
    cursor.execute("SELECT COUNT(*) FROM org_audit_entries")
    count = cursor.fetchone()[0]
    print(f"Audit entries count: {count}")
    
    # Show all entries
    cursor.execute("SELECT id, employee_id, resource_id, operation, decision, reason, timestamp FROM org_audit_entries")
    rows = cursor.fetchall()
    for row in rows:
        print(f"  {row}")

conn.close()
