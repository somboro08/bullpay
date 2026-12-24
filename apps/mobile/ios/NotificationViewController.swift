import UserNotifications
import UserNotificationsUI
import UIKit

/// Extension iOS la plus proche du modal flottant Android :
/// s'affiche directement lorsque l'utilisateur appuie longuement / déroule la bannière push
/// (sans même quitter Facebook, Instagram ou LinkedIn).
class NotificationViewController: UIViewController, UNNotificationContentExtension {
    @IBOutlet var titleLabel: UILabel?
    @IBOutlet var amountLabel: UILabel?

    func didReceive(_ notification: UNNotification) {
        let userInfo = notification.request.content.userInfo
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
        switch response.actionIdentifier {
        case "BULLPAY_APPROVE":
            // TODO: appeler POST /v1/payments/requests/{id}/confirm après Face ID / preuve matérielle
            completion(.dismiss)
        case "BULLPAY_REJECT":
            // TODO: appeler POST /v1/payments/requests/{id}/reject
            completion(.dismiss)
        default:
            completion(.dismissAndForwardAction)
        }
    }
}
