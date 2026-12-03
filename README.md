# Treningheten
[![Github Stars](https://img.shields.io/github/stars/aunefyren/treningheten?style=for-the-badge)](https://github.com/aunefyren/treningheten)
[![Github Forks](https://img.shields.io/github/forks/aunefyren/treningheten?style=for-the-badge)](https://github.com/aunefyren/treningheten)
[![Docker Pulls](https://img.shields.io/docker/pulls/aunefyren/treningheten?style=for-the-badge)](https://hub.docker.com/r/aunefyren/treningheten)
[![Newest Release](https://img.shields.io/github/v/release/aunefyren/treningheten?style=for-the-badge)](https://github.com/aunefyren/treningheten/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/aunefyren/treningheten?style=for-the-badge)](https://go.dev/dl/)
[![Test Coverage](https://img.shields.io/endpoint?url=https%3A%2F%2Fgist.githubusercontent.com%2Faunefyren%2F8c408c7c3b5033bc569630ec63b7f498%2Fraw%2Ftreningheten-coverage.json&style=for-the-badge)](https://github.com/aunefyren/treningheten/actions/workflows/go.yml)

<br>
<br>

[![Donate](https://img.shields.io/badge/PayPal-Buy%20me%20coffee-blue?style=for-the-badge)](https://www.paypal.com/donate/?hosted_button_id=YRKMNM4S8VNBS) 

Like the project? Have too much money? Buy me a coffee or something! ☕️

<br>
<br>

## Introduction

Treningheten is a web-based platform for tracking workouts. A workout season is set with a start and end-date defined. Users join the season with a weekly workout goal. Then users track their workouts within the platform, showing their percentage completion of each week. If a user achieves 100% or more, a workout-streak is added to the leaderboard. The point is to motivate each other to reach a personal workout goal!

<br>
<br>

![Image showing the wishlist section of Treningheten.](https://raw.githubusercontent.com/aunefyren/treningheten/main/web/assets/images/dashboard_example.png?raw=true)

<br>
<br>

## Features

- User registration and verification using invitation codes and e-mail
- Season-based workout periods
- Weekly workout tracking
- Dynamic leaderboard and season history
- Compete to uphold streaks and win prices from other users by spinning a wheel of fortune
- Admin interface for management (in progress)
- Sick leave for when unable to work out
- Saved workouts: a season can let extra workouts make up a later short week — see [docs/flexible-workouts.md](docs/flexible-workouts.md)
- Achievements given when certain actions are done
- Wrapped: a year in review told as a story of slides, from your workouts, records, seasons and soundtrack, with an AI summary (Ollama) and a share image, offered on the front page in December and January — see [docs/wrapped.md](docs/wrapped.md)
- OAuth 2.0 authorization server for API access (authorization-code + PKCE, dynamic client registration, refresh tokens) — see [docs/oauth.md](docs/oauth.md)
- Personal Access Tokens for scripts and integrations, managed from your account page — see [docs/pat.md](docs/pat.md)
- MCP (Model Context Protocol) server so AI assistants can read your training data (e.g. feedback on your latest run) — see [docs/mcp.md](docs/mcp.md)