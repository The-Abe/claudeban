# Claudeban

I want to create a workflow using the tools I already have, which are tmux, nvim and claude code.
Currently running multiple Claude sessions is a pain, with all the switching around, and keeping track of what project is at what stage.

## Directories

I want a directory structure like this:
- tasks/
  - drafts/ (Tasks that aren't meant to be processed yet)
  - todo/ (Tasks that are ready for Claude to process)
  - progress/ (Tasks currently being worked on)
  - waiting/ (Tasks waiting for user input or other tasks)
  - review/ (Tasks that are completed by Claude but need manual confirmation on completeness)
  - done/ (Tasks that are completed, for archive purposes)

## Tasks

Tasks should be simple markdown files with a description of the work to be done, required frontmatter and a timestamped worklog.

A task needs:
- Name (RFC id, branch name, etc)
- Project (The project directory to run this task on)
- Description of the work that needs to happen

## Process

I then want a simple process to watch these directories and act on changes.
A task should spawn it's own claude terminal session in the "Claude" tmux session.
The tmux window should be "projectname:taskname".

## Skill

The sessions should know about this process and that they need to log their work in the task file and move it to the appropiate directory. Also Claude should be able to create new tasks with the required frontmatter.

## Portability

I want this whole process to be available in this directory in a git repo, so I can share this flow with coworkers or others.
