import LocalAuthentication
import UserNotifications
import UserNotificationsUI
import UIKit

/// Extension iOS affichée directement lorsque l'utilisateur appuie longuement / déroule la bannière push
/// (sans quitter Facebook, Instagram ou LinkedIn).
class NotificationViewController: UIViewController, UNNotificationContentExtension {
    @IBOutlet var titleLabel: UILabel?
    @IBOutlet var amountLabel: UILabel?

    private let apiBaseURL = "http://localhost:8080"
    private var paymentID: String?

    func didReceive(_ notification: UNNotification) {
        let userInfo = notification.request.content.userInfo
        paymentID = userInfo["payment_id"] as? String
        let merchant = userInfo["merchant_name"] as? String ?? "Marchand vérifié"
        let amount = userInfo["amount_minor"] as? String ?? "—"
        let currency = userInfo["currency"] as? String ?? "XOF"

        titleLabel?.text = merchant
        amountLabel?.text = "\(amount) \(currency)"
    }

    func didReceive(
        _ response: UNNotificationResponse,
        completionHandler completion: @escaping (UNNotificationContentExtensionResponseOption) -> Void
    ) {
        guard let id = paymentID else {
            completion(.dismissAndForwardAction)
            return
        }

        switch response.actionIdentifier {
        case "BULLPAY_APPROVE":
            authenticateWithBiometrics(reason: "Confirmer le paiement Bullpay") { [weak self] success in
                guard success else {
                    completion(.doNotDismiss)
                    return
                }
                // En production : signer "<paymentId>|<digits>|biometric" via Secure Enclave (SecKeyCreateSignature).
                self?.postDecision(
                    paymentID: id,
                    action: "confirm",
                    payload: ["auth_method": "biometric"]
                ) {
                    completion(.dismiss)
                }
            }
        case "BULLPAY_REJECT":
            postDecision(
                paymentID: id,
                action: "reject",
                payload: ["reason": "user_cancelled"]
            ) {
                completion(.dismiss)
            }
        default:
            completion(.dismissAndForwardAction)
        }
    }

    private func authenticateWithBiometrics(reason: String, completion: @escaping (Bool) -> Void) {
        let context = LAContext()
        var error: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &error) else {
            completion(false)
            return
        }
        context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason) { ok, _ in
            DispatchQueue.main.async {
                completion(ok)
            }
        }
    }

    private func postDecision(paymentID: String, action: String, payload: [String: Any], done: @escaping () -> Void) {
        guard let url = URL(string: "\(apiBaseURL)/v1/payments/requests/\(paymentID)/\(action)") else {
            done()
            return
        }
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try? JSONSerialization.data(withJSONObject: payload)

        URLSession.shared.dataTask(with: request) { _, _, _ in
            DispatchQueue.main.async { done() }
        }.resume()
    }
}
