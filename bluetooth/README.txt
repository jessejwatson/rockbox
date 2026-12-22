Bluetooth controller firmware patch (quaver: B-T01)
===================================================

BCM43430A1.hcd
    The Cypress (now Infineon) patch for the CYW43438 / BCM43430A1
    Bluetooth controller, as on the Raspberry Pi 3B, Zero W and Pico W:
    HCI vendor command records (Write_RAM, then Launch_RAM) that the
    firmware sends to the controller each time Bluetooth is turned on.
    Used on the Eros Q / Hifiwalker H2, hardware revision 4 (an AzureWave
    AW-NM372SM module with a CYW43438).

    From:    https://github.com/RPi-Distro/bluez-firmware
             debian/firmware/broadcom/BCM43430A1.hcd
             (commit 1ab230d88ed3dcd871b31810b68fb5eb960801e9, 2021-10-02,
             "Add bluetooth firmare of Cypress for Raspberry Pi")
    SHA256:  c096ad4a5c3f06ed7d69eba246bf89ada9acba64a5b6f51b1e9c12f99bb1e1a7
    Size:    30049 bytes, 121 records

    Unmodified. Not part of Rockbox or Quaver, and not under the GPL.

LICENCE.cypress.txt
    Its licence: the Cypress Wireless Connectivity Devices Driver End User
    License Agreement (Source and Binary Distribution), as published with
    it (RPi-Distro's LICENSE.cypress, the text of linux-firmware's
    LICENCE.cypress). It allows reproducing and distributing the software
    in object code form, solely for use in connection with Cypress
    integrated circuit products, which the CYW43438 is.

Installed to /.rockbox/bluetooth/ by tools/buildzip.pl (erosqnative), only in
builds with QUAVER_BLUETOOTH.
