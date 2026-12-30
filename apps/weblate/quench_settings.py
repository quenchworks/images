# Upstream's container settings, with the static files at the read-only place this image collected them to.
from weblate.settings_docker import *  # noqa: F403

STATIC_ROOT = "/opt/weblate/static"
