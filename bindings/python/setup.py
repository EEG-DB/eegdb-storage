import platform
import sysconfig

from wheel.bdist_wheel import bdist_wheel
from setuptools import Distribution, setup


class BinaryDistribution(Distribution):
    """Mark wheels containing the bundled native library as platform-specific."""

    def has_ext_modules(self):
        return True


class PlatformWheel(bdist_wheel):
    def get_tag(self):
        python_tag, abi_tag, platform_tag = super().get_tag()
        if sysconfig.get_platform().startswith("macosx-"):
            version = sysconfig.get_platform().split("-")[1]
            platform_tag = f"macosx_{version.replace('.', '_')}_{platform.machine()}"
        return python_tag, abi_tag, platform_tag


setup(distclass=BinaryDistribution, cmdclass={"bdist_wheel": PlatformWheel})
