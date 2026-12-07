# gunicorn entry point: wger's WSGI app with whitenoise serving the collected /static/
# (wger leaves static files to nginx outside DEBUG).
from django.conf import settings
from whitenoise import WhiteNoise

from wger.wsgi import application as _wger

application = WhiteNoise(_wger, root=settings.STATIC_ROOT, prefix=settings.STATIC_URL.lstrip('/'))
