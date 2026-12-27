import sqlite3

conn = sqlite3.connect("C:/Users/saiku/Downloads/pipelock-main/data/orgguard.db")
cursor = conn.cursor()

# List all tables
cursor.execute("SELECT name FROM sqlite_master WHERE type='table'")
tables = cursor.fetchall()
print("Tables in database:")
for t in tables:
    print(f"  {t[0]}")

# Check audit entries count
try:
    cursor.execute("SELECT COUNT(*) FROM org_audit_entries")
    count = cursor.fetchone()[0]
    print(f"\norg_audit_entries count: {count}")
except Exception as e:
    print(f"\norg_audit_entries error: {e}")

# Show all tables with row counts
for t in tables:
    tname = t[0]
    try:
        cursor.execute(f"SELECT COUNT(*) FROM {tname}")
        count = cursor.fetchone()[0]
        print(f"  {tname}: {count} rows")
    except Exception as e:
        print(f"  {tname}: ERROR - {e}")

conn.close()
