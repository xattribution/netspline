#!/bin/sh
# Two devices, a server, a home network, a VPN and the internet, in network namespaces.
# Which way files take, and how long they stand still when a network comes or goes.
# TestRoutesFound: how soon an open screen shows the home network.
# Needs root, iproute2 and /dev/net/tun. Takes about half an hour.
#   sh ci/routes-test.sh [scenario]
# With NETSPLINE_TEST_TOLD=1 the devices hear of another network from the system, as on a Mac or an
# iPhone, instead of looking every two seconds.
set -e
cd "$(dirname "$0")/.."
NETSPLINE_TEST_NETNS=1 go test -count=1 -v -timeout 60m -run "^TestRoutes(Found)?\$${1:+/$1}" ./server
