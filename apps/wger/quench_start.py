# Container start, in place of upstream's bash entrypoint: JWT keys, migrate, load the fixtures on an empty database
# with the admin password from WGER_ADMIN_PASSWORD (the fixture's "adminadmin" is never kept), set the site URL, run
# gunicorn.
import json
import os
import sys
from base64 import urlsafe_b64encode

os.environ.setdefault('DJANGO_SETTINGS_MODULE', 'settings.main')
data = os.environ.get('WGER_DATA_DIR', '/var/lib/wger')
os.makedirs(os.environ.get('DJANGO_MEDIA_ROOT', os.path.join(data, 'media')), exist_ok=True)

# The app API signs RS256 JWTs. Keys not in the environment: generate a keypair once (as generate-jwt-keys does)
# and keep it on the data volume, so tokens survive a restart.
if not (os.environ.get('JWT_PRIVATE_KEY') and os.environ.get('JWT_PUBLIC_KEY')):
    path = os.path.join(data, 'jwt-keys.json')
    if not os.path.exists(path):
        from cryptography.hazmat.primitives.asymmetric import rsa
        from jwt.algorithms import RSAAlgorithm

        priv = json.loads(RSAAlgorithm.to_jwk(rsa.generate_private_key(public_exponent=65537, key_size=2048)))
        priv.update(alg='RS256', kid='wger')
        pub = {k: priv[k] for k in ('kty', 'n', 'e', 'alg', 'kid')}
        keys = {k: urlsafe_b64encode(json.dumps(v).encode()).decode() for k, v in (('JWT_PRIVATE_KEY', priv), ('JWT_PUBLIC_KEY', pub))}
        with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), 'w') as f:
            json.dump(keys, f)
        print(f'*** Generated a JWT keypair into {path}')
    with open(path) as f:
        os.environ.update(json.load(f))

import django

django.setup()

from django.contrib.auth.models import User
from django.core.management import call_command

from wger import tasks

fresh = not tasks.database_initialised()
call_command('migrate', interactive=False)
if fresh:
    print('*** Empty database: loading the fixtures')
    tasks.load_fixtures.body(None)
    admin = User.objects.get(username='admin')
    password = os.environ.get('WGER_ADMIN_PASSWORD', '')
    if password:
        admin.set_password(password)
        print('*** Set the admin password from WGER_ADMIN_PASSWORD')
    else:
        admin.set_unusable_password()
        print('*** WGER_ADMIN_PASSWORD is not set: the admin user has no usable password')
    admin.save()
call_command('set-site-url')

gunicorn = os.path.join(os.path.dirname(sys.executable), 'gunicorn')
port = os.environ.get('WGER_PORT', '8000')
os.execv(gunicorn, [gunicorn, 'quench_wsgi:application', '--preload', '--bind', f'0.0.0.0:{port}'])
