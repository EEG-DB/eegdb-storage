from wheel.bdist_wheel import bdist_wheel
from setuptools import Distribution, setup


class BinaryDistribution(Distribution):
    """Mark wheels containing the bundled native library as platform-specific."""

    def has_ext_modules(self):
        return True


class PlatformWheel(bdist_wheel):
    def get_tag(self):
        _, _, platform_tag = super().get_tag()
        return "py3", "none", platform_tag


setup(distclass=BinaryDistribution, cmdclass={"bdist_wheel": PlatformWheel})
