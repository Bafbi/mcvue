import csv
import sys
import os

def get_name(address):
    """
    Extracts a friendly name from a server address.
    Removes port and common technical prefixes like 'mc', 'play', etc.
    """
    # Remove port if present
    addr = address.split(':')[0]
    parts = addr.split('.')
    
    # Common technical prefixes to ignore for naming
    prefixes = {'mc', 'play', 'sp', 'game', 'go', 'alpha', 'serverprive'}
    
    for part in parts:
        if part.lower() not in prefixes:
            return part
    return parts[0]

def convert_csv_to_toml(csv_path, toml_path):
    if not os.path.exists(csv_path):
        print(f"Error: {csv_path} not found.")
        sys.exit(1)

    servers = []
    with open(csv_path, 'r') as f:
        reader = csv.DictReader(f, skipinitialspace=True)
        for row in reader:
            addr = row['ip'].strip()
            # Skip empty or HTTP URLs
            if not addr or addr.startswith('http'):
                continue
            
            name = get_name(addr)
            clean_addr = addr.split(':')[0]
            port = None
            if ':' in addr:
                try:
                    port = int(addr.split(':')[1])
                except ValueError:
                    pass
            
            server = {
                'name': name,
                'address': clean_addr
            }
            if port:
                server['port'] = port
            servers.append(server)

    toml_content = [
        '[service]',
        'name = "pinger"',
        '',
        '[defaults]',
        'interval = "10s"',
        'timeout = "5s"',
        'backoff_initial = "20s"',
        'backoff_max = "2m"',
        'backoff_multiplier = 1.2',
        ''
    ]

    for s in servers:
        toml_content.append('[[servers]]')
        toml_content.append(f'name = "{s["name"]}"')
        toml_content.append(f'address = "{s["address"]}"')
        if 'port' in s:
            toml_content.append(f'port = {s["port"]}')
        toml_content.append('')

    with open(toml_path, 'w') as f:
        f.write('\n'.join(toml_content))

if __name__ == "__main__":
    CSV_FILE = 'test/table-panel.csv'
    TOML_FILE = 'test/configs/pinger-static.toml'
    convert_csv_to_toml(CSV_FILE, TOML_FILE)
