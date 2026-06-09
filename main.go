package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	gitlab "gitlab.com/gitlab-org/api/client-go"
)

const (
	defaultInactiveDays = 30
	minimalAccessLevel  = 5 // GitLab minimal access level
)

func main() {
	log.SetFlags(0)
	fmt.Printf("\n Running Gitlab SaaS - Inactive Users Report \n")
	var (
		gitlabURL    = flag.String("url", "https://gitlab.com", "GitLab instance URL (e.g., https://gitlab.com)")
		gitlabToken  = flag.String("token", "", "GitLab personal access token, Owner level permissions")
		inactiveDays = flag.Int("days", defaultInactiveDays, "Number of days of inactivity before changing to minimal access")
		groupID      = flag.Int("group-id", 0, "GitLab root group ID to process (required)")
		dryRun       = flag.Bool("dry-run", true, "Report Changes planned without taking action")
		verbose      = flag.Bool("verbose", true, "Enable verbose messages")
	)
	flag.Parse()
	// Validate required flags
	if *gitlabURL == "" {
		gitlabURLFromEnv := os.Getenv("GITLAB_URL")
		if gitlabURLFromEnv == "" {
			log.Fatal("GitLab URL is required. Use -url flag or set GITLAB_URL environment variable")
		}
		*gitlabURL = gitlabURLFromEnv
	}
	if *gitlabToken == "" {
		gitlabTokenFromEnv := os.Getenv("GITLAB_TOKEN")
		if gitlabTokenFromEnv == "" {
			log.Fatal("GitLab token is required. Use -token flag or set GITLAB_TOKEN environment variable")
		}
		*gitlabToken = gitlabTokenFromEnv
	}
	if *groupID == 0 {
		log.Fatal("GitLab group ID is required. Use -group-id flag")
	}
	// Create GitLab Client
	git, err := gitlab.NewClient(*gitlabToken, gitlab.WithBaseURL(*gitlabURL))
	if err != nil {
		log.Fatalf("Failed to create GitLab Client: %v", err)
	}
	// Calculate cutoff date
	today := time.Now()
	lookBackDate := today.AddDate(0, 0, -(*inactiveDays))
	lookBack := lookBackDate.String() // String comparison as *gitlab.ISOTime doesn't currently support some time functions
	if *verbose {
		log.Printf("\n Connected to GitLab instance: %s", *gitlabURL)
		log.Printf("\n Looking for users inactive for more than %d days", *inactiveDays)
		fmt.Printf("\n Lookback date : %v", lookBack)
	}
	// Process users
	var updatedCount int
	var skippedCount int
	var errorCount int
	// Get all users who are members of this root level project
	users, err := getAllUsers(git, *groupID, *verbose)
	if err != nil {
		log.Fatalf("Failed to get users: %v", err)
	}
	if *verbose {
		log.Printf("\n Found %d total users", len(users))
	}
	for _, user := range users {
		// Get user's last activity date
		lastActivityDate, err := getUserLastActivity(git, user.ID, *verbose)
		if err != nil {
			if *verbose {
				log.Printf("\n Warning: Could not get last activity for user %s (ID: %d): %v", user.Username, user.ID, err)
			}
			errorCount++
			continue
		}
		// Skip if no last activity found
		if lastActivityDate == nil {
			if *verbose {
				log.Printf("\n Skipping user %s (ID: %d): No last activity found", user.Username, user.ID)
			}
			skippedCount++
			continue
		}
		lastActivity := lastActivityDate.String()
		// Check if last activity is before cutoff date
		if lastActivity < lookBack {
			if *dryRun {
				log.Printf("\n [DRY-RUN] Would demote user %s (ID: %d) - last active: %s", user.Username, user.ID, lastActivity)
			} else {
				err := updateUserToMinimal(git, *groupID, user.ID, *verbose)
				if err != nil {
					log.Printf("\n Error: Unable to move user to Minimal Access for user %s (ID: %d): %v", user.Username, user.ID, err)
					errorCount++
				} else {
					updatedCount++
				}
			}
		}
	}
	// Print summary
	if *dryRun {
		fmt.Println("\n Dry Run Enabled")
	}
	fmt.Println("\n=== Summary ===")
	fmt.Printf("\n Total users processed: %d\n", len(users))
	fmt.Printf("\n Users updated to minimal : %d\n", updatedCount)
	fmt.Printf("\n Users skipped: %d\n", skippedCount)
	fmt.Printf("\n Errors: %d\n", errorCount)
}

// getAllUsers creates a slice containing all users who have access to the root project
func getAllUsers(git *gitlab.Client, groupID int, verbose bool) ([]*gitlab.GroupMember, error) {
	var allUsers []*gitlab.GroupMember
	page := 1
	perPage := 100
	listGroupMembersOptions := &gitlab.ListGroupMembersOptions{
		ListOptions: gitlab.ListOptions{
			PerPage: perPage,
			Page:    page,
		},
	}
	for {
		users, resp, err := git.Groups.ListGroupMembers(groupID, listGroupMembersOptions)
		if err != nil {
			log.Fatalf("Failed to get users: %v", err)
		}

		allUsers = append(allUsers, users...)

		if verbose {
			log.Printf("\n Fetched page %d: %d users (total so far: %d)", page, len(users), len(allUsers))
		}

		// Check if we've reached the last page
		if resp.NextPage == 0 {
			// We're done
			break
		}
		page = resp.NextPage
	}
	return allUsers, nil
}

// getUserLastActivity gets the last activity date for a user
func getUserLastActivity(git *gitlab.Client, userID int, verbose bool) (*time.Time, error) {
	// Get user details which includes last_activity_on (if available in API version)
	getUserOptions := &gitlab.GetUsersOptions{}
	user, _, err := git.Users.GetUser(userID, *getUserOptions)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}
	// Prefer LastSignInAt if available (requires admin token)
	if user.LastSignInAt != nil {
		return user.LastSignInAt, nil
	}
	// Fall back to contribution events (works with group/project tokens)
	listContributionEventsOptions := &gitlab.ListContributionEventsOptions{}
	events, _, err := git.Users.ListUserContributionEvents(userID, listContributionEventsOptions)
	if err == nil && len(events) > 0 {
		return events[0].CreatedAt, nil
	}
	// Last resort: use CreatedAt so the user is not silently skipped
	if user.CreatedAt != nil {
		return user.CreatedAt, nil
	}
	return nil, fmt.Errorf("no activity information available for user")
}

// updateUserToMinimal removes user access to all subgroups & projects, and updates a user's access level to minimal for the root group
func updateUserToMinimal(git *gitlab.Client, groupID int, userID int, verbose bool) error {
	// Update user's access level in all projects they're a member of
	// Note: This requires admin access or appropriate permissions
	page := 1
	perPage := 100
	updatedProjects := 0
	updatedGroups := 0
	listDescendantGroupsOptions := &gitlab.ListDescendantGroupsOptions{
		ListOptions: gitlab.ListOptions{
			PerPage: perPage,
			Page:    page,
		},
	}
	subgroups, _, err := git.Groups.ListDescendantGroups(groupID, listDescendantGroupsOptions)
	if err != nil {
		// This might fail if we don't have permission, but continue anyway
		if verbose {
			log.Printf("Warning: Could not update user projects_limit: %v", err)
		}
	}
	for _, subGroup := range subgroups {
		listGroupProjectsOptions := &gitlab.ListGroupProjectsOptions{
			ListOptions: gitlab.ListOptions{
				PerPage: perPage,
				Page:    page,
			},
		}
		projects, resp, err := git.Groups.ListGroupProjects(subGroup, listGroupProjectsOptions)
		if err != nil {
			if verbose {
				log.Printf("Warning: Could not list projects: %v", err)
			}
			break
		}
		for _, project := range projects {
			member, _, err := git.ProjectMembers.GetProjectMember(project.ID, userID)
			if err == nil && member != nil {
				if member.AccessLevel != minimalAccessLevel {
					// Remove project levels access grants while leaving group level access in place
					resp, err := git.ProjectMembers.DeleteProjectMember(project.ID, userID)
					if err != nil {
						if verbose {
							log.Printf("Warning: Could not list projects: %v", err)
						}
						break
					}
					if resp.NextPage == 0 {
						break
					}
					page = resp.NextPage
				}
			}
		}
		if resp.NextPage == 0 {
			break
		}
		page = resp.NextPage
	}
	memberRoleID := minimalAccessLevel
	//  Finally, set user to minimal at the root group level
	// Set user's projects_limit to 0 (common for minimal  users)
	editGroupMemberOptions := &gitlab.EditGroupMemberOptions{
		MemberRoleID: &memberRoleID,
	}
	something, resp, err := git.GroupMembers.EditGroupMember(groupID, userID, editGroupMemberOptions)
	if err != nil {
		log.Printf("Warning: Could not list projects: %v", something)
		log.Printf("Warning: Could not list projects: %v", resp)
		// This might fail if we don't have permission, but continue anyway
		if verbose {
			log.Printf("Warning: Could not update user projects_limit: %v", err)
		}
	}
	if verbose {
		log.Printf("Updated user access: %d projects, %d groups", updatedProjects, updatedGroups)
	}
	return nil
}
