package com.shishobooks.shisho

import android.annotation.SuppressLint
import android.content.Context
import android.content.SharedPreferences
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import androidx.core.content.edit
import com.shishobooks.shisho.core.CredentialNotKept
import com.shishobooks.shisho.core.Credentials
import com.shishobooks.shisho.core.Installation
import com.shishobooks.shisho.core.Settings
import java.io.IOException
import java.security.GeneralSecurityException
import java.security.KeyStore
import java.security.ProviderException
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Each account's credential, encrypted with a key that never leaves the
 * device's keystore.
 */
class KeystoreCredentials(context: Context) : Credentials {
    private val kept = context.getSharedPreferences("credentials", Context.MODE_PRIVATE)

    override fun contains(accountId: String): Boolean = kept.contains(accountId)

    override fun get(accountId: String): String? = try {
        val sealed = kept.getString(accountId, null)
        // Never made here: with no key there's nothing it could decrypt, as
        // after a restore onto another device, and the account signs in again.
        val key = key()
        if (sealed == null || key == null) {
            null
        } else {
            val bytes = Base64.decode(sealed, Base64.NO_WRAP)
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(TAG_BITS, bytes, 0, IV_BYTES))
            cipher.doFinal(bytes, IV_BYTES, bytes.size - IV_BYTES).decodeToString()
        }
    } catch (_: GeneralSecurityException) {
        null
    } catch (_: IOException) {
        null
    } catch (_: ProviderException) {
        null
    } catch (_: IllegalArgumentException) {
        null
    }

    // Its own edit drops whether it reached the disk.
    @SuppressLint("UseKtx")
    override fun set(accountId: String, credential: String) {
        val sealed = try {
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.ENCRYPT_MODE, key() ?: makeKey())
            cipher.iv + cipher.doFinal(credential.encodeToByteArray())
        } catch (error: GeneralSecurityException) {
            throw CredentialNotKept(error)
        } catch (error: IOException) {
            throw CredentialNotKept(error)
        } catch (error: ProviderException) {
            // The keystore itself failed.
            throw CredentialNotKept(error)
        }
        val before = kept.getString(accountId, null)
        if (!kept.edit().putString(accountId, Base64.encodeToString(sealed, Base64.NO_WRAP)).commit()) {
            // It's in memory even so.
            kept.edit { putString(accountId, before) }
            throw CredentialNotKept()
        }
    }

    override fun remove(accountId: String) = kept.edit { remove(accountId) }

    private fun key(): SecretKey? = KeyStore.getInstance(PROVIDER).apply { load(null) }.getKey(ALIAS, null) as? SecretKey

    private fun makeKey(): SecretKey = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, PROVIDER).apply {
        init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build(),
        )
    }.generateKey()

    private companion object {
        const val PROVIDER = "AndroidKeyStore"
        const val ALIAS = "credentials"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val TAG_BITS = 128
        const val IV_BYTES = 12
    }
}

/** The app's settings on this device. */
class PreferenceSettings(private val preferences: SharedPreferences) : Settings {
    override val keys: Set<String> get() = preferences.all.keys
    override fun string(key: String): String? = preferences.getString(key, null)
    override fun set(key: String, value: String?) = preferences.edit { if (value == null) remove(key) else putString(key, value) }
}

/**
 * What this installation is, with an id made the first time it's asked. An
 * install from before ids came from the ANDROID_ID keeps the random one it
 * made.
 */
@SuppressLint("HardwareIds") // Hashed with the package name, and only to tell the user's own server this phone signed in before.
fun installation(context: Context, settings: Settings): Installation {
    val id = settings.string("installation") ?: Installation.newId(
        android.provider.Settings.Secure.getString(context.contentResolver, android.provider.Settings.Secure.ANDROID_ID),
        context.packageName,
    ) { UUID.randomUUID().toString() }.also { settings.set("installation", it) }
    // The name in Settings' About phone, which any app may read.
    val given = android.provider.Settings.Global.getString(context.contentResolver, android.provider.Settings.Global.DEVICE_NAME)
    val name = Installation.deviceName(given, Build.MANUFACTURER, Build.MODEL)
    return Installation(id, "${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})", name)
}

/**
 * The device's network: whether there is one, whether it's unmetered Wi-Fi or
 * Ethernet, and which it is, since a server on one Wi-Fi may not be on another.
 */
data class DeviceNetwork(val available: Boolean, val unmetered: Boolean, val id: Long = 0)

/**
 * Calls onChange with the device's network now, and whenever it changes, on
 * a background thread.
 */
fun watchNetwork(context: Context, onChange: (DeviceNetwork) -> Unit): DeviceNetwork {
    val manager = context.getSystemService(ConnectivityManager::class.java)
    fun weigh(network: Network, capabilities: NetworkCapabilities) = DeviceNetwork(
        available = true,
        unmetered = capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) &&
            (capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || capabilities.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)),
        id = network.networkHandle,
    )
    manager.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
        override fun onCapabilitiesChanged(network: Network, networkCapabilities: NetworkCapabilities) = onChange(weigh(network, networkCapabilities))
        override fun onLost(network: Network) = onChange(DeviceNetwork(available = false, unmetered = false))
    })
    val network = manager.activeNetwork
    val now = network?.let(manager::getNetworkCapabilities)
    return if (network == null || now == null) DeviceNetwork(available = false, unmetered = false) else weigh(network, now)
}
