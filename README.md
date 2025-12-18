# GitLab Inactive Users Report for SaaS

This script changes users to Minimal Access if their last activity exceeds a set look-back date (30 days, by default)
Minimal Access changes the user from a billable seat to a non-billable seat.


## Usage

### Basic Usage

```bash
go run main.go -url https://gitlab.com -token YOUR_GITLAB_TOKEN
```

### Using Environment Variables

```bash
export GITLAB_URL=https://gitlab.com
export GITLAB_TOKEN="your_token_here"
go run main.go
```

### Command Line Options

- `-url`: GitLab instance URL (e.g., `https://gitlab.com` or `https://gitlab.example.com`)
- `-token`: GitLab personal access token or project token
- `-days`: Number of days of inactivity before changing to guest (default: 30)
- `-dry-run`: Preview changes without making them (default: false)
- `-verbose`: Enable verbose logging (default: false)


## Information on GitLab Access Levels

- **Minimal Access (05)**: No Group or Project access, seat is a non-licensed seat (free)
- **Guest (10)**: Can view projects and issues
- **Reporter (20)**: Can view and comment
- **Developer (30)**: Can push code and manage issues
- **Maintainer (40)**: Can manage project settings
- **Owner (50)**: Full access


## License

MIT

