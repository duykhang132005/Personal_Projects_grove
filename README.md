# Grove

Grove is a calm, nature-themed personal todo app that lives in your browser. Organize tasks, plan your week, and grow a little garden as you get things done.

**Try it live:** [Grove on GitHub Pages](https://duykhang132005.github.io/Personal_Projects_grove/)

## What you can do

- **Today:** See what is overdue, due today, and coming up next.
- **Calendar:** Switch between week and month views to plan ahead. Click `+` on any day (or double-click the day) to add a task for that date.
- **List:** Browse, filter, and search all of your tasks by title.
- **Projects:** Group related tasks into color-coded projects with custom icons.
- **Task details:** Add descriptions, priorities, due dates and times, tags, links, notes, breakdowns, and mini-steps.
- **Repeating tasks:** Set tasks to repeat daily, on weekdays, weekly, or monthly. Finishing one schedules the next.
- **Garden & Emporium:** Water your plant daily and finish tasks to grow a new plant each week, keep a weekly streak going, and browse past months in the Emporium.
- **Undo:** Deleting a task or project, importing a backup, or resetting sample data shows an Undo bar so you can step back right away.

## Helpful shortcuts

| Key | What it does |
| --- | --- |
| `n` | Add a new task |
| `/` | Jump to the task search box |
| `?` | Open the shortcut guide |
| `Esc` | Close a popup, or clear the search box |

## Your data

When you use the demo, or when sign-in is not set up, everything stays private in your own browser with no account or server required. Use the sidebar buttons to export a backup file, import one later, or reset to the sample tasks.

When sign-in is set up, the first visit asks you to pick one:

- **Try the demo:** sample tasks saved only in this browser. Demo data is never uploaded.
- **Sign in with Google:** your own tasks, saved in this browser and synced to the Grove server so your other devices stay in step. Grove keeps working offline and sends your changes when you are back online.

The sidebar shows which mode you are in and lets you switch or sign out. Export and import work in both modes, so you can move demo tasks into your account by exporting them in demo mode and importing them after you sign in. Tasks saved before sign-in existed become your demo data.

The `api/` folder holds the sync server. Grove works fully without it.

You can also install Grove as an app: use Add to Home Screen on your phone, or the Install app option in your desktop browser. Once installed, it opens in its own window and keeps working offline.

### Turning on sign-in (developers)

Copy `.env.example` to `.env.local` and set `VITE_API_URL` (the API address) and `VITE_GOOGLE_CLIENT_ID` (your Google OAuth web client id). If either is empty, sign-in stays hidden. For GitHub Pages, add both as repository variables (Settings > Secrets and variables > Actions > Variables); the deploy workflow passes them to the build.

## License

MIT License. Copyright (c) 2026 Khang Nguyen. See [LICENSE](LICENSE).
